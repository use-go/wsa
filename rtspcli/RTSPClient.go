package rtspcli

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/gortsplib/v5/pkg/format/rtph264"
	"github.com/pion/rtp"
)

type CodecType uint8

const (
	CodecH264 CodecType = iota + 1
	CodecAAC
)

type Packet struct {
	Stream   int
	Type     CodecType
	Data     []byte
	PTS      time.Duration
	KeyFrame bool
}

type Stream struct {
	Codec CodecType
}

func (s Stream) IsAudio() bool {
	return s.Codec == CodecAAC
}

func (s Stream) IsVideo() bool {
	return s.Codec == CodecH264
}

type SocketChannel struct {
	client    *gortsplib.Client
	url       *base.URL
	streams   []*Stream
	packets   chan Packet
	errors    chan error
	done      chan struct{}
	closeOnce sync.Once
}

func Connect(uri string) (*SocketChannel, error) {
	u, err := base.ParseURL(uri)
	if err != nil {
		return nil, fmt.Errorf("parse RTSP URL: %w", err)
	}
	if u.Scheme != "rtsp" && u.Scheme != "rtsps" {
		return nil, fmt.Errorf("unsupported RTSP scheme %q", u.Scheme)
	}
	protocol := gortsplib.ProtocolTCP
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	client := &gortsplib.Client{
		Scheme:       u.Scheme,
		Host:         u.Host,
		Protocol:     &protocol,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 3 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, address)
		},
	}
	if err := client.Start(); err != nil {
		return nil, fmt.Errorf("connect RTSP: %w", err)
	}
	return &SocketChannel{
		client:  client,
		url:     u,
		packets: make(chan Packet, 64),
		errors:  make(chan error, 1),
		done:    make(chan struct{}),
	}, nil
}

func Open(hostURL string) (cli *SocketChannel, err error) {
	cli, err = Connect(hostURL)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			cli.Close()
		}
	}()
	desc, _, err := cli.client.Describe(cli.url)
	if err != nil {
		return nil, fmt.Errorf("RTSP DESCRIBE: %w", err)
	}
	for _, media := range desc.Medias {
		for _, forma := range media.Formats {
			switch typed := forma.(type) {
			case *format.H264:
				if err := cli.setupH264(desc.BaseURL, media, typed); err != nil {
					return nil, err
				}
			case *format.MPEG4Audio:
				if err := cli.setupAAC(desc.BaseURL, media, typed); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(cli.streams) == 0 {
		return nil, errors.New("RTSP stream has no supported H264 or AAC media")
	}
	if _, err := cli.client.Play(nil); err != nil {
		return nil, fmt.Errorf("RTSP PLAY: %w", err)
	}
	return cli, nil
}

func (cli *SocketChannel) setupH264(baseURL *base.URL, media *description.Media, forma *format.H264) error {
	decoder, err := forma.CreateDecoder()
	if err != nil {
		return fmt.Errorf("create H264 RTP decoder: %w", err)
	}
	if _, err := cli.client.Setup(baseURL, media, 0, 0); err != nil {
		return fmt.Errorf("setup media: %w", err)
	}
	index := len(cli.streams)
	cli.streams = append(cli.streams, &Stream{Codec: CodecH264})
	var lastPTS int64
	ptsAvailable := false
	cli.client.OnPacketRTP(media, forma, func(pkt *rtp.Packet) {
		if pts, ok := cli.client.PacketPTS(media, pkt); ok {
			lastPTS = pts
			ptsAvailable = true
		}
		au, timestamp, err := decoder.Decode2(pkt)
		if err != nil {
			if !errors.Is(err, rtph264.ErrNonStartingPacketAndNoPrevious) && !errors.Is(err, rtph264.ErrMorePacketsNeeded) {
				cli.reportError(fmt.Errorf("decode H264 RTP: %w", err))
			}
			return
		}
		if !ptsAvailable {
			return
		}
		pts := lastPTS + int64(int32(timestamp-pkt.Timestamp))
		ptsDuration := time.Duration(pts) * time.Second / time.Duration(forma.ClockRate())
		keyFrame := false
		for _, nalu := range au {
			if len(nalu) > 0 && nalu[0]&0x1f == 5 {
				keyFrame = true
			}
		}
		cli.enqueue(Packet{
			Stream: index, Type: CodecH264, Data: annexBToAVCC(au),
			PTS: ptsDuration, KeyFrame: keyFrame,
		})
	})
	return nil
}

func (cli *SocketChannel) setupAAC(baseURL *base.URL, media *description.Media, forma *format.MPEG4Audio) error {
	decoder, err := forma.CreateDecoder()
	if err != nil {
		return fmt.Errorf("create AAC RTP decoder: %w", err)
	}
	if _, err := cli.client.Setup(baseURL, media, 0, 0); err != nil {
		return fmt.Errorf("setup media: %w", err)
	}
	index := len(cli.streams)
	cli.streams = append(cli.streams, &Stream{Codec: CodecAAC})
	cli.client.OnPacketRTP(media, forma, func(pkt *rtp.Packet) {
		aus, err := decoder.Decode(pkt)
		if err != nil {
			cli.reportError(fmt.Errorf("decode AAC RTP: %w", err))
			return
		}
		pts, ok := cli.client.PacketPTS(media, pkt)
		if !ok {
			return
		}
		samplesPerFrame := int64(1024)
		if forma.Config.FrameLengthFlag {
			samplesPerFrame = 960
		}
		for auIndex, au := range aus {
			cli.enqueue(Packet{
				Stream: index, Type: CodecAAC, Data: au,
				PTS: time.Duration(pts+int64(auIndex)*samplesPerFrame) * time.Second / time.Duration(forma.ClockRate()),
			})
		}
	})
	return nil
}

func (cli *SocketChannel) ReadPacket() (Packet, error) {
	select {
	case <-cli.done:
		return Packet{}, io.EOF
	default:
	}
	select {
	case packet := <-cli.packets:
		return packet, nil
	case err := <-cli.errors:
		return Packet{}, err
	case <-cli.done:
		return Packet{}, io.EOF
	}
}

func (cli *SocketChannel) enqueue(packet Packet) {
	select {
	case cli.packets <- packet:
	case <-cli.done:
	default:
		cli.reportError(errors.New("RTSP packet queue is full"))
	}
}

func (cli *SocketChannel) reportError(err error) {
	select {
	case cli.errors <- err:
	default:
	}
}

func (cli *SocketChannel) Forward(string) (string, error) {
	return "", errors.New("raw RTSP forwarding is unavailable on a managed gortsplib client")
}

func (cli *SocketChannel) Close() error {
	if cli == nil {
		return nil
	}
	cli.closeOnce.Do(func() {
		close(cli.done)
		if cli.client != nil {
			cli.client.Close()
		}
	})
	return nil
}

func Close(cli *SocketChannel) error {
	return cli.Close()
}

func annexBToAVCC(au [][]byte) []byte {
	size := 0
	for _, nalu := range au {
		size += 4 + len(nalu)
	}
	data := make([]byte, size)
	offset := 0
	for _, nalu := range au {
		binary.BigEndian.PutUint32(data[offset:offset+4], uint32(len(nalu)))
		offset += 4
		copy(data[offset:], nalu)
		offset += len(nalu)
	}
	return data
}
