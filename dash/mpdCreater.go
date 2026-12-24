package dash

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"time"
)

const (
	ProfileISOLive = "urn:mpeg:dash:profile:isoff-live:2011"
	dynamicMPD     = "dynamic"
	MPDXMLNS       = "urn:mpeg:dash:schema:mpd:2011"
	SchemeIdUri    = "urn:mpeg:dash:23003:3:audio_channel_configuration:2011"
)

type MPD struct {
	ID                    string      `xml:"id,attr"`
	Profiles              string      `xml:"profiles,attr"`
	Type                  string      `xml:"type,attr"`
	AvailabilityStartTime string      `xml:"availabilityStartTime,attr"`
	PublishTime           string      `xml:"publishTime,attr"`
	MinimumUpdatePeriod   string      `xml:"minimumUpdatePeriod,attr,omitempty"`
	MinBufferTime         string      `xml:"minBufferTime,attr"`
	Xmlns                 string      `xml:"xmlns,attr"`
	Period                []PeriodXML `xml:"Period"`
}

type PeriodXML struct {
	ID            string             `xml:"id,attr"`
	AdaptationSet []AdaptationSetXML `xml:"AdaptationSet"`
}

type AdaptationSetXML struct {
	Lang                      string                        `xml:"lang,attr,omitempty"`
	MimeType                  string                        `xml:"mimeType,attr"`
	Codecs                    string                        `xml:"codecs,attr,omitempty"`
	AudioChannelConfiguration *AudioChannelConfigurationXML `xml:"AudioChannelConfiguration,omitempty"`
	SegmentTemplate           SegmentTemplateXML            `xml:"SegmentTemplate"`
	Representation            []RepresentationXML           `xml:"Representation,omitempty"`
}

type SegmentTemplateXML struct {
	Media           string              `xml:"media,attr"`
	Initialization  string              `xml:"initialization,attr"`
	StartNumber     string              `xml:"startNumber,attr"`
	TimeScale       string              `xml:"timescale,attr"`
	SegmentTimeline *SegmentTimelineXML `xml:"SegmentTimeline,omitempty"`
}

type SegmentTimelineXML struct {
	S []SegmentTimelineDesc `xml:"S"`
}

type SegmentTimelineDesc struct {
	T string `xml:"t,attr,omitempty"`
	D string `xml:"d,attr"`
	R string `xml:"r,attr,omitempty"`
}

type RepresentationXML struct {
	ID                string `xml:"id,attr"`
	Bandwidth         string `xml:"bandwidth,attr"`
	Width             string `xml:"width,attr,omitempty"`
	Height            string `xml:"height,attr,omitempty"`
	FrameRate         string `xml:"frameRate,attr,omitempty"`
	AudioSamplingRate string `xml:"audioSamplingRate,attr,omitempty"`
}

type AudioChannelConfigurationXML struct {
	SchemeIdUri string `xml:"schemeIdUri,attr"`
	Value       int    `xml:"value,attr"`
}

func (s *mp4Slicer) GetMPD() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	period := PeriodXML{ID: "0"}
	period.AdaptationSet = append(period.AdaptationSet,
		s.videoAdaptationSet())
	if s.audioConfig != nil {
		period.AdaptationSet = append(period.AdaptationSet,
			s.audioAdaptationSet())
	}
	doc := MPD{
		ID:                    "live",
		Profiles:              ProfileISOLive,
		Type:                  dynamicMPD,
		AvailabilityStartTime: s.startTime.Format(time.RFC3339),
		PublishTime:           time.Now().UTC().Format(time.RFC3339),
		MinimumUpdatePeriod:   "PT1S",
		MinBufferTime:         "PT1S",
		Xmlns:                 MPDXMLNS,
		Period:                []PeriodXML{period},
	}
	data, err := xml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), data...), nil
}

func (s *mp4Slicer) videoAdaptationSet() AdaptationSetXML {
	representation := RepresentationXML{
		ID:        "video0",
		Bandwidth: strconv.Itoa(max(s.width*s.height*3, 128000)),
		Width:     strconv.Itoa(s.width),
		Height:    strconv.Itoa(s.height),
	}
	if s.fps > 0 {
		representation.FrameRate = strconv.Itoa(s.fps)
	}
	return AdaptationSetXML{
		MimeType:        "video/mp4",
		Codecs:          s.videoCodec,
		SegmentTemplate: segmentTemplate("video_video0", 1000, s.videoSegments),
		Representation:  []RepresentationXML{representation},
	}
}

func (s *mp4Slicer) audioAdaptationSet() AdaptationSetXML {
	rate := s.audioConfig.SamplingFrequency
	return AdaptationSetXML{
		MimeType: "audio/mp4",
		Codecs:   fmt.Sprintf("mp4a.40.%d", s.audioConfig.ObjectType),
		AudioChannelConfiguration: &AudioChannelConfigurationXML{
			SchemeIdUri: SchemeIdUri,
			Value:       s.audioConfig.NrChannels(),
		},
		SegmentTemplate: segmentTemplate("audio_audio0", uint32(rate), s.audioSegments),
		Representation: []RepresentationXML{{
			ID:                "audio0",
			Bandwidth:         "128000",
			AudioSamplingRate: strconv.Itoa(rate),
		}},
	}
}

func segmentTemplate(prefix string, timescale uint32, segments []segmentDescription) SegmentTemplateXML {
	startNumber := uint32(1)
	if len(segments) > 0 {
		startNumber = segments[0].number
	}
	template := SegmentTemplateXML{
		Media:          prefix + "_$Number$_mp4.m4s",
		Initialization: prefix + "_init_mp4.m4s",
		StartNumber:    strconv.FormatUint(uint64(startNumber), 10),
		TimeScale:      strconv.FormatUint(uint64(timescale), 10),
		SegmentTimeline: &SegmentTimelineXML{
			S: make([]SegmentTimelineDesc, 0, len(segments)),
		},
	}
	for _, segment := range segments {
		template.SegmentTimeline.S = append(template.SegmentTimeline.S, SegmentTimelineDesc{
			T: strconv.FormatInt(segment.start, 10),
			D: strconv.FormatUint(segment.duration, 10),
		})
	}
	return template
}
