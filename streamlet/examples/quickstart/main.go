package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
	"github.com/use-go/websocket-streamserver/sdk"
)

const streamName = "quickstart"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "QUICKSTART FAIL:", err)
		os.Exit(1)
	}
}

func run() error {
	publisher, err := sdk.NewRTMPPublisher(sdk.RTMPConfig{Stream: streamName})
	if err != nil {
		return fmt.Errorf("connect RTMP (is the quickstart server running?): %w", err)
	}
	defer publisher.Close()
	player, err := sdk.NewWebSocketPlayer(sdk.WebSocketConfig{Stream: streamName, ReadTimeout: 10 * time.Second})
	if err != nil {
		return fmt.Errorf("start WebSocket playback: %w", err)
	}
	defer player.Close()

	samples := []sdk.AVCSample{
		{Data: []byte{0, 0, 0, 6, 0x65, 1, 2, 3, 4, 5}, KeyFrame: true},
		{Data: []byte{0, 0, 0, 6, 0x65, 1, 2, 3, 4, 5}, DTS: 40 * time.Millisecond, KeyFrame: true},
	}
	if err := publisher.PublishAVC(demoAVCConfig(), samples); err != nil {
		return fmt.Errorf("publish AVC protocol sample: %w", err)
	}
	slice, err := player.ReadSlice()
	if err != nil {
		return fmt.Errorf("read fMP4 slice: %w", err)
	}
	if slice.Type != sdk.MediaVideo {
		return fmt.Errorf("received media type %d, want video", slice.Type)
	}
	if err := checkMetrics(); err != nil {
		return err
	}
	fmt.Printf("QUICKSTART PASS video_slice=%d bytes (synthetic protocol sample)\n", len(slice.Data))
	return nil
}

func demoAVCConfig() []byte {
	sps, err := hex.DecodeString("67640020accac05005bb0169e0000003002000000c9c4c000432380008647c12401cb1c31380")
	if err != nil {
		panic(err)
	}
	avcC, err := mp4.CreateAvcC([][]byte{sps}, [][]byte{{0x68, 0xb5, 0xdf, 0x20}}, true)
	if err != nil {
		panic(err)
	}
	var config bytes.Buffer
	if err := avcC.DecConfRec.Encode(&config); err != nil {
		panic(err)
	}
	return config.Bytes()
}

func checkMetrics() error {
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get("http://127.0.0.1:8888/metrics")
	if err != nil {
		return fmt.Errorf("read metrics: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("metrics returned %s", response.Status)
	}
	var metrics struct {
		Sources int `json:"sources"`
		Sinks   int `json:"sinks"`
	}
	if err := json.NewDecoder(response.Body).Decode(&metrics); err != nil {
		return fmt.Errorf("decode metrics: %w", err)
	}
	if metrics.Sources < 1 || metrics.Sinks < 1 {
		return fmt.Errorf("metrics sources=%d sinks=%d, want at least 1", metrics.Sources, metrics.Sinks)
	}
	return nil
}
