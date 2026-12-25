package dash

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Eyevinn/mp4ff/aac"
	"github.com/Eyevinn/mp4ff/mp4"
	"github.com/use-go/websocket-streamserver/mediatype/flv"
	"github.com/use-go/websocket-streamserver/mediatype/h264"
)

const maxDASHSegments = 5

type segmentDescription struct {
	number   uint32
	start    int64
	duration uint64
}

type pendingAudioSample struct {
	dts  int64
	data []byte
}

type mp4Slicer struct {
	mu             sync.Mutex
	receiver       *FMP4Cache
	targetDuration int64
	startTime      time.Time
	sps            []byte
	videoCodec     string
	width          int
	height         int
	fps            int
	audioConfig    *aac.AudioSpecificConfig
	video          *mp4.MediaSegment
	videoStart     int64
	lastVideoDTS   int64
	lastVideoDur   uint32
	videoSequence  uint32
	audioSequence  uint32
	audio          []pendingAudioSample
	videoSegments  []segmentDescription
	audioSegments  []segmentDescription
}

func newMP4Slicer(videoHeader, audioHeader *flv.FlvTag, receiver *FMP4Cache, targetDuration time.Duration) (*mp4Slicer, error) {
	if receiver == nil || targetDuration <= 0 {
		return nil, errors.New("invalid DASH slicer configuration")
	}
	sps, pps, err := parseAVCConfig(videoHeader)
	if err != nil {
		return nil, err
	}
	init := mp4.CreateEmptyInit()
	trak := init.AddEmptyTrack(1000, "video", "und")
	if err := trak.SetAVCDescriptor("avc1", sps, pps, true); err != nil {
		return nil, fmt.Errorf("create AVC descriptor: %w", err)
	}
	videoInit, err := encodeInit(init)
	if err != nil {
		return nil, err
	}
	receiver.VideoHeaderGenerated(videoInit)
	width, height, fps := h264.ParseSPS(sps[0])
	slicer := &mp4Slicer{
		receiver:       receiver,
		targetDuration: targetDuration.Milliseconds(),
		startTime:      time.Now().UTC(),
		sps:            sps[0],
		width:          width,
		height:         height,
		fps:            fps,
		lastVideoDur:   40,
	}
	if len(sps[0]) >= 4 {
		slicer.videoCodec = fmt.Sprintf("avc1.%02x%02x%02x", sps[0][1], sps[0][2], sps[0][3])
	}
	if fps > 0 {
		slicer.lastVideoDur = uint32(1000 / fps)
	}
	if audioHeader != nil {
		asc, audioInit, err := createAACInit(audioHeader)
		if err != nil {
			return nil, err
		}
		slicer.audioConfig = asc
		receiver.AudioHeaderGenerated(audioInit)
	}
	return slicer, nil
}

func (s *mp4Slicer) AddH264Frame(data []byte, dts int64, compositionTime int32) error {
	if dts < 0 {
		return errors.New("negative H264 DTS")
	}
	keyFrame, err := inspectAVCSample(data)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.video != nil {
		if dts <= s.lastVideoDTS {
			return errors.New("non-monotonic H264 DTS")
		}
		s.setLastVideoDuration(dts)
		if keyFrame && dts-s.videoStart >= s.targetDuration {
			if err := s.flushVideo(dts); err != nil {
				return err
			}
		}
	}
	if s.video == nil && !keyFrame {
		return nil
	}
	if s.video == nil {
		s.video = mp4.NewMediaSegment()
		fragment, err := mp4.CreateFragment(s.videoSequence+1, 1)
		if err != nil {
			return err
		}
		s.video.AddFragment(fragment)
		s.videoStart = dts
		s.lastVideoDur = 40
	}
	flags := mp4.NonSyncSampleFlags
	if keyFrame {
		flags = mp4.SyncSampleFlags
	}
	if err := s.video.Fragments[0].AddFullSampleToTrack(mp4.FullSample{
		Sample: mp4.Sample{
			Flags:                 flags,
			Dur:                   s.lastVideoDur,
			Size:                  uint32(len(data)),
			CompositionTimeOffset: compositionTime,
		},
		DecodeTime: uint64(dts),
		Data:       data,
	}, 1); err != nil {
		return err
	}
	s.lastVideoDTS = dts
	return nil
}

func (s *mp4Slicer) AddAACFrame(data []byte, dts int64) error {
	if s.audioConfig == nil || dts < 0 || len(data) == 0 {
		return errors.New("invalid AAC frame")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.video == nil {
		return nil
	}
	audioDTS := scaleMilliseconds(dts, uint32(s.audioConfig.SamplingFrequency))
	if len(s.audio) > 0 && audioDTS <= s.audio[len(s.audio)-1].dts {
		return errors.New("non-monotonic AAC DTS")
	}
	s.audio = append(s.audio, pendingAudioSample{dts: audioDTS, data: bytes.Clone(data)})
	return nil
}

func (s *mp4Slicer) setLastVideoDuration(dts int64) {
	trun := s.video.Fragments[0].Moof.Traf.Trun
	if len(trun.Samples) == 0 {
		return
	}
	duration := dts - s.lastVideoDTS
	trun.Samples[len(trun.Samples)-1].Dur = uint32(duration)
}

func (s *mp4Slicer) flushVideo(end int64) error {
	segment := s.video
	duration := end - s.videoStart
	data, err := encodeMediaSegment(segment)
	if err != nil {
		return err
	}
	s.videoSequence++
	s.receiver.VideoSegmentGenerated(data, int64(s.videoSequence), int(duration))
	s.videoSegments = appendSegmentDescription(s.videoSegments, segmentDescription{
		number: s.videoSequence, start: s.videoStart, duration: uint64(duration),
	})
	if err := s.flushAudio(end); err != nil {
		return err
	}
	s.video = nil
	return nil
}

func (s *mp4Slicer) flushAudio(videoEnd int64) error {
	if s.audioConfig == nil || len(s.audio) == 0 {
		return nil
	}
	end := scaleMilliseconds(videoEnd, uint32(s.audioConfig.SamplingFrequency))
	count := 0
	for count < len(s.audio) && s.audio[count].dts < end {
		count++
	}
	if count == 0 {
		return nil
	}
	segment := mp4.NewMediaSegment()
	fragment, err := mp4.CreateFragment(s.audioSequence+1, 1)
	if err != nil {
		return err
	}
	segment.AddFragment(fragment)
	for _, pending := range s.audio[:count] {
		if err := fragment.AddFullSampleToTrack(mp4.FullSample{
			Sample: mp4.Sample{
				Flags: mp4.SyncSampleFlags,
				Dur:   s.audioConfig.CoreSamplesPerFrame(),
				Size:  uint32(len(pending.data)),
			},
			DecodeTime: uint64(pending.dts),
			Data:       pending.data,
		}, 1); err != nil {
			return err
		}
	}
	data, err := encodeMediaSegment(segment)
	if err != nil {
		return err
	}
	s.audioSequence++
	s.receiver.AudioSegmentGenerated(data, int64(s.audioSequence), 0)
	s.audioSegments = appendSegmentDescription(s.audioSegments, segmentDescription{
		number: s.audioSequence,
		start:  s.audio[0].dts,
		duration: uint64(s.audio[count-1].dts - s.audio[0].dts +
			int64(s.audioConfig.CoreSamplesPerFrame())),
	})
	s.audio = append(s.audio[:0], s.audio[count:]...)
	return nil
}

func appendSegmentDescription(descriptions []segmentDescription, description segmentDescription) []segmentDescription {
	descriptions = append(descriptions, description)
	if len(descriptions) > maxDASHSegments {
		descriptions = append(descriptions[:0], descriptions[len(descriptions)-maxDASHSegments:]...)
	}
	return descriptions
}

func scaleMilliseconds(milliseconds int64, timescale uint32) int64 {
	return milliseconds * int64(timescale) / 1000
}

func parseAVCConfig(tag *flv.FlvTag) (sps, pps [][]byte, err error) {
	if tag == nil || len(tag.Data) < 11 || tag.Data[0]&0xf != flv.CodecIDAVC || tag.Data[1] != flv.AVCHeader {
		return nil, nil, errors.New("invalid AVC sequence header")
	}
	config := tag.Data[5:]
	if config[4]&3 != 3 {
		return nil, nil, errors.New("only four-byte AVC NALU lengths are supported")
	}
	offset := 6
	sps, err = parseParameterSets(config, &offset, int(config[5]&0x1f))
	if err != nil {
		return nil, nil, err
	}
	if offset >= len(config) {
		return nil, nil, errors.New("missing AVC PPS count")
	}
	ppsCount := int(config[offset])
	offset++
	pps, err = parseParameterSets(config, &offset, ppsCount)
	if err != nil || len(sps) == 0 || len(pps) == 0 {
		return nil, nil, errors.New("AVC configuration requires SPS and PPS")
	}
	return sps, pps, nil
}

func parseParameterSets(data []byte, offset *int, count int) ([][]byte, error) {
	sets := make([][]byte, 0, count)
	for i := 0; i < count; i++ {
		if *offset+2 > len(data) {
			return nil, errors.New("truncated AVC parameter set length")
		}
		size := int(binary.BigEndian.Uint16(data[*offset : *offset+2]))
		*offset += 2
		if size == 0 || *offset+size > len(data) {
			return nil, errors.New("truncated AVC parameter set")
		}
		sets = append(sets, bytes.Clone(data[*offset:*offset+size]))
		*offset += size
	}
	return sets, nil
}

func inspectAVCSample(data []byte) (bool, error) {
	keyFrame := false
	for offset := 0; offset < len(data); {
		if len(data)-offset < 4 {
			return false, errors.New("truncated AVC NALU length")
		}
		size := uint64(binary.BigEndian.Uint32(data[offset : offset+4]))
		offset += 4
		if size == 0 || size > uint64(len(data)-offset) {
			return false, errors.New("truncated AVC NALU")
		}
		if data[offset]&0x1f == 5 {
			keyFrame = true
		}
		offset += int(size)
	}
	return keyFrame, nil
}

func createAACInit(tag *flv.FlvTag) (*aac.AudioSpecificConfig, []byte, error) {
	if len(tag.Data) < 4 || tag.Data[0]>>4 != flv.SoundFormatAAC || tag.Data[1] != flv.AACSequenceHeader {
		return nil, nil, errors.New("invalid AAC sequence header")
	}
	asc, err := aac.DecodeAudioSpecificConfig(bytes.NewReader(tag.Data[2:]))
	if err != nil {
		return nil, nil, fmt.Errorf("decode AAC configuration: %w", err)
	}
	if asc.ObjectType != aac.AAClc || asc.SBRPresentFlag || asc.PSPresentFlag {
		return nil, nil, errors.New("only AAC-LC without SBR/PS is supported")
	}
	init := mp4.CreateEmptyInit()
	trak := init.AddEmptyTrack(uint32(asc.SamplingFrequency), "audio", "und")
	if err := trak.SetAACDescriptorFromConfig(asc); err != nil {
		return nil, nil, err
	}
	data, err := encodeInit(init)
	return asc, data, err
}

func encodeInit(init *mp4.InitSegment) ([]byte, error) {
	var buf bytes.Buffer
	if err := init.Encode(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeMediaSegment(segment *mp4.MediaSegment) ([]byte, error) {
	var buf bytes.Buffer
	if err := segment.Encode(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
