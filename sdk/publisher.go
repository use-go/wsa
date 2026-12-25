package sdk

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/use-go/websocket-streamserver/rtmp"
)

const (
	// DefaultRTMPURL is the quickstart RTMP application URL.
	DefaultRTMPURL = "rtmp://127.0.0.1:2935/live"
	// DefaultStream is used when the stream name is empty.
	DefaultStream = "demo"
)

// RTMPConfig configures an RTMP publisher. Empty fields select quickstart defaults.
type RTMPConfig struct {
	URL            string
	Stream         string
	DialTimeout    time.Duration
	CommandTimeout time.Duration
}

// AVCSample is one AVCC access unit with decode and composition timestamps.
type AVCSample struct {
	Data            []byte
	DTS             time.Duration
	CompositionTime time.Duration
	KeyFrame        bool
}

// RTMPPublisher publishes AVC media to one RTMP stream.
type RTMPPublisher struct {
	conn           net.Conn
	rtmp           *rtmp.RTMP
	commandTimeout time.Duration
	closeOnce      sync.Once
	closeErr       error
}

// NewRTMPPublisher connects and waits for NetStream.Publish.Start.
func NewRTMPPublisher(config RTMPConfig) (*RTMPPublisher, error) {
	config, app, address, err := normalizeRTMPConfig(config)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("tcp", address, config.DialTimeout)
	if err != nil {
		return nil, fmt.Errorf("dial RTMP: %w", err)
	}
	publisher := &RTMPPublisher{conn: conn, commandTimeout: config.CommandTimeout}
	connected := false
	defer func() {
		if !connected {
			conn.Close()
		}
	}()
	if err := conn.SetDeadline(time.Now().Add(config.DialTimeout)); err != nil {
		return nil, err
	}
	if err := rtmpHandshake(conn); err != nil {
		return nil, fmt.Errorf("RTMP handshake: %w", err)
	}
	instance := &rtmp.RTMP{}
	instance.Init(conn)
	instance.Link.App = app
	instance.Link.Path = config.Stream
	instance.Link.TcUrl = config.URL
	publisher.rtmp = instance
	if err := instance.Connect(true); err != nil {
		return nil, fmt.Errorf("RTMP connect: %w", err)
	}
	if _, _, err := publisher.readInvoke(); err != nil {
		return nil, err
	}
	if err := instance.CreateStream(); err != nil {
		return nil, fmt.Errorf("RTMP createStream: %w", err)
	}
	streamID, err := publisher.waitStreamID()
	if err != nil {
		return nil, err
	}
	instance.StreamID = streamID
	if err := publisher.sendPublish(); err != nil {
		return nil, err
	}
	if err := publisher.waitForCode("NetStream.Publish.Start"); err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	connected = true
	return publisher, nil
}

func normalizeRTMPConfig(config RTMPConfig) (RTMPConfig, string, string, error) {
	if config.URL == "" {
		config.URL = DefaultRTMPURL
	}
	if config.Stream == "" {
		config.Stream = DefaultStream
	}
	if config.DialTimeout == 0 {
		config.DialTimeout = 5 * time.Second
	}
	if config.CommandTimeout == 0 {
		config.CommandTimeout = 10 * time.Second
	}
	if config.DialTimeout < 0 || config.CommandTimeout < 0 {
		return config, "", "", errors.New("RTMP timeouts must be positive")
	}
	u, err := url.Parse(config.URL)
	if err != nil {
		return config, "", "", fmt.Errorf("parse RTMP URL: %w", err)
	}
	if u.Scheme != "rtmp" || u.Host == "" {
		return config, "", "", errors.New("RTMP URL must use rtmp://host[:port]/app")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return config, "", "", errors.New("RTMP credentials, query and fragments are not supported")
	}
	app := strings.Trim(u.Path, "/")
	if app == "" || strings.Contains(config.Stream, "/") {
		return config, "", "", errors.New("RTMP app and stream name are required")
	}
	config.URL = "rtmp://" + u.Host + "/" + app
	return config, app, u.Host, nil
}

func rtmpHandshake(conn net.Conn) error {
	if _, err := conn.Write(append([]byte{3}, make([]byte, 1536)...)); err != nil {
		return err
	}
	response := make([]byte, 1+1536+1536)
	if _, err := io.ReadFull(conn, response); err != nil {
		return err
	}
	_, err := conn.Write(response[1 : 1+1536])
	return err
}

func (p *RTMPPublisher) readInvoke() (*rtmp.RTMPPacket, *rtmp.AMF0Object, error) {
	deadline := time.Now().Add(p.commandTimeout)
	if err := p.conn.SetReadDeadline(deadline); err != nil {
		return nil, nil, err
	}
	for time.Now().Before(deadline) {
		packet, err := p.rtmp.ReadPacket()
		if err != nil {
			return nil, nil, fmt.Errorf("read RTMP result: %w", err)
		}
		if packet == nil || packet.MessageTypeID != rtmp.RTMP_PACKET_TYPE_INVOKE || len(packet.Body) < 2 {
			continue
		}
		command, err := rtmp.AMF0DecodeString(packet.Body[1:])
		if err != nil || (command != "_result" && command != "onStatus") {
			continue
		}
		object, err := rtmp.AMF0DecodeObj(packet.Body)
		if err != nil {
			return nil, nil, fmt.Errorf("decode RTMP result: %w", err)
		}
		if object != nil && object.Props.Len() > 0 {
			return packet, object, nil
		}
	}
	return nil, nil, errors.New("timeout waiting for RTMP result")
}

func (p *RTMPPublisher) waitStreamID() (uint32, error) {
	_, object, err := p.readInvoke()
	if err != nil {
		return 0, err
	}
	property := object.AMF0GetPropByIndex(3)
	if property == nil || property.Value.NumValue == 0 {
		return 0, errors.New("createStream result missing stream id")
	}
	return uint32(property.Value.NumValue), nil
}

func (p *RTMPPublisher) sendPublish() error {
	encoder := &rtmp.AMF0Encoder{}
	encoder.Init()
	encoder.EncodeString("publish")
	p.rtmp.NumInvokes++
	encoder.EncodeNumber(float64(p.rtmp.NumInvokes))
	encoder.AppendByte(rtmp.TAMF0Null)
	encoder.EncodeString(p.rtmp.Link.Path)
	encoder.EncodeString("live")
	body, err := encoder.GetData()
	if err != nil {
		return err
	}
	return p.rtmp.SendPacket(&rtmp.RTMPPacket{
		ChunkStreamID: rtmp.RTMP_channel_AV, MessageTypeID: rtmp.RTMP_PACKET_TYPE_INVOKE,
		MessageStreamID: p.rtmp.StreamID, Body: body, MessageLength: uint32(len(body)),
	}, true)
}

func (p *RTMPPublisher) waitForCode(code string) error {
	for {
		packet, _, err := p.readInvoke()
		if err != nil {
			return err
		}
		if bytes.Contains(packet.Body, []byte(code)) {
			return nil
		}
		if bytes.Contains(packet.Body, []byte("error")) || bytes.Contains(packet.Body, []byte("Failed")) || bytes.Contains(packet.Body, []byte("BadName")) {
			return errors.New("RTMP publish rejected")
		}
	}
}

// PublishAVC sends an AVC decoder configuration record followed by samples.
func (p *RTMPPublisher) PublishAVC(config []byte, samples []AVCSample) error {
	if len(config) == 0 {
		return errors.New("AVC decoder config is required")
	}
	if len(samples) == 0 {
		return errors.New("at least one AVC sample is required")
	}
	var previousDTS time.Duration
	for index, sample := range samples {
		if len(sample.Data) == 0 {
			return fmt.Errorf("AVC sample %d is empty", index)
		}
		if sample.DTS < 0 || (index > 0 && sample.DTS < previousDTS) {
			return fmt.Errorf("AVC sample %d has non-monotonic DTS", index)
		}
		previousDTS = sample.DTS
	}
	if p == nil || p.conn == nil || p.rtmp == nil {
		return errors.New("RTMP publisher is closed")
	}
	if err := p.conn.SetWriteDeadline(time.Now().Add(p.commandTimeout)); err != nil {
		return err
	}
	defer p.conn.SetWriteDeadline(time.Time{})
	header := append([]byte{0x17, 0, 0, 0, 0}, config...)
	if err := p.sendVideo(header, 0); err != nil {
		return err
	}
	for _, sample := range samples {
		if err := p.sendVideo(avcVideoTagData(sample), uint32(sample.DTS/time.Millisecond)); err != nil {
			return err
		}
	}
	return nil
}

func (p *RTMPPublisher) sendVideo(data []byte, timestamp uint32) error {
	return p.rtmp.SendPacket(&rtmp.RTMPPacket{
		ChunkStreamID: rtmp.RTMP_channel_AV, MessageTypeID: rtmp.RTMP_PACKET_TYPE_VIDEO,
		MessageStreamID: p.rtmp.StreamID, TimeStamp: timestamp,
		Body: data, MessageLength: uint32(len(data)),
	}, true)
}

func avcVideoTagData(sample AVCSample) []byte {
	frameType := byte(2)
	if sample.KeyFrame {
		frameType = 1
	}
	composition := uint32(int32(sample.CompositionTime / time.Millisecond))
	data := []byte{frameType<<4 | 7, 1, byte(composition >> 16), byte(composition >> 8), byte(composition)}
	return append(data, sample.Data...)
}

// Close closes the underlying connection. It is safe to call repeatedly.
func (p *RTMPPublisher) Close() error {
	if p == nil {
		return nil
	}
	p.closeOnce.Do(func() {
		if p.conn != nil {
			p.closeErr = p.conn.Close()
		}
	})
	return p.closeErr
}
