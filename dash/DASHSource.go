package dash

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/use-go/websocket-streamserver/events/eStreamerEvent"
	"github.com/use-go/websocket-streamserver/logger"
	"github.com/use-go/websocket-streamserver/mediatype/flv"
	"github.com/use-go/websocket-streamserver/utils"
	"github.com/use-go/websocket-streamserver/wssapi"
)

// DASHSource description
type DASHSource struct {
	clientID   string
	chSvr      chan bool
	chValid    bool
	streamName string
	sinkAdded  bool
	inSvr      bool

	slicer        *mp4Slicer
	mediaReceiver *FMP4Cache
	audioHeader   *flv.FlvTag
	videoHeader   *flv.FlvTag
}

func (dashSource *DASHSource) serveHTTP(reqType, param string, w http.ResponseWriter, req *http.Request) {
	if reqType != MpdPREFIX && dashSource.mediaReceiver == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch reqType {
	case MpdPREFIX:
		dashSource.serveMPD(param, w, req)
	case VideoPREFIX:
		//logger.LOGD(param)
		dashSource.serveVideo(param, w, req)
	case AudioPREFIX:
		//logger.LOGD(param)
		dashSource.serveAudio(param, w, req)
	}
}

func (dashSource *DASHSource) serveMPD(param string, w http.ResponseWriter, req *http.Request) {

	if nil == dashSource.slicer {
		w.WriteHeader(404)
		return
	}
	mpd, err := dashSource.slicer.GetMPD()
	if err != nil {
		logger.LOGE(err.Error())
		return
	}
	//mpd,err=utils.ReadFileAll("mpd/taotao.mpd")
	//if err!=nil{
	//	logger.LOGE(err.Error())
	//	return
	//}
	w.Header().Set("Content-Type", "application/dash+xml")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Write(mpd)

}

func (dashSource *DASHSource) serveVideo(param string, w http.ResponseWriter, req *http.Request) {
	var data []byte
	var err error
	if strings.Contains(param, "_init_") {
		data, err = dashSource.mediaReceiver.GetVideoHeader()
	} else {
		id := int64(0)
		fmt.Sscanf(param, "video_video0_%d_mp4.m4s", &id)
		data, err = dashSource.mediaReceiver.GetVideoSegment(id)
	}
	if err != nil {
		w.WriteHeader(404)
		return
	}

	w.Write(data)
}

func (dashSource *DASHSource) serveAudio(param string, w http.ResponseWriter, req *http.Request) {
	var data []byte
	var err error
	if strings.Contains(param, "_init_") {
		data, err = dashSource.mediaReceiver.GetAudioHeader()
	} else {
		id := int64(0)
		fmt.Sscanf(param, "audio_audio0_%d_mp4.m4s", &id)
		data, err = dashSource.mediaReceiver.GetAudioSegment(id)
	}
	if err != nil {
		w.WriteHeader(404)
		return
	}
	w.Write(data)
}

func (dashSource *DASHSource) Init(msg *wssapi.Msg) (err error) {

	//dashSource.slicer=dashSlicer.NEWSlicer(true,2000,10000,5)

	var ok bool
	dashSource.streamName, ok = msg.Param1.(string)
	if false == ok {
		return errors.New("invalid param init DASH source")
	}
	dashSource.chSvr, ok = msg.Param2.(chan bool)
	if false == ok {
		dashSource.chValid = false
		return errors.New("invalid param init hls source")
	}
	dashSource.chValid = true
	dashSource.clientID = utils.GenerateGUID()
	taskAddSink := &eStreamerEvent.EveAddSink{
		StreamName: dashSource.streamName,
		SinkId:     dashSource.clientID,
		Sinker:     dashSource}

	if err := wssapi.HandleTask(taskAddSink); err != nil {
		return fmt.Errorf("register DASH sink: %w", err)
	}

	return
}

// Start action
func (dashSource *DASHSource) Start(msg *wssapi.Msg) (err error) {
	return
}

func (dashSource *DASHSource) Stop(msg *wssapi.Msg) (err error) {
	if dashSource.sinkAdded {
		logger.LOGD("del sink:" + dashSource.clientID)
		taskDelSink := &eStreamerEvent.EveDelSink{}
		taskDelSink.StreamName = dashSource.streamName
		taskDelSink.SinkId = dashSource.clientID
		go wssapi.HandleTask(taskDelSink)
		dashSource.sinkAdded = false
		logger.LOGT("del sinker:" + dashSource.clientID)
	}
	if dashSource.inSvr {
		service.Del(dashSource.streamName, dashSource.clientID)
	}
	if dashSource.chValid {
		close(dashSource.chSvr)
		dashSource.chValid = false
	}
	return
}

func (dashSource *DASHSource) GetType() string {
	return ""
}

func (dashSource *DASHSource) HandleTask(task wssapi.Task) (err error) {
	return
}

func (dashSource *DASHSource) ProcessMessage(msg *wssapi.Msg) (err error) {
	switch msg.Type {
	case wssapi.MsgGetSourceNotify:
		if dashSource.chValid {
			dashSource.chSvr <- true
			dashSource.inSvr = true
			close(dashSource.chSvr)
			dashSource.chValid = false
		}
		dashSource.sinkAdded = true
	case wssapi.MsgGetSourceFailed:
		dashSource.Stop(nil)
	case wssapi.MsgPlayStart:
		dashSource.sinkAdded = true
	case wssapi.MsgPlayStop:
		dashSource.Stop(nil)
	case wssapi.MsgFlvTag:
		return dashSource.addFlvTag(msg.Param1.(*flv.FlvTag))
	}
	return
}

func (dashSource *DASHSource) createSlicer() error {
	if dashSource.videoHeader == nil {
		return errors.New("missing video header")
	}
	receiver := NewFMP4Cache(maxDASHSegments)
	slicer, err := newMP4Slicer(dashSource.videoHeader, dashSource.audioHeader, receiver, time.Second)
	if err != nil {
		return err
	}
	dashSource.mediaReceiver = receiver
	dashSource.slicer = slicer
	return nil
}

func (dashSource *DASHSource) addFlvTag(tag *flv.FlvTag) error {
	if tag == nil {
		return errors.New("nil FLV tag")
	}
	switch tag.TagType {
	case flv.FlvTagAudio:
		if len(tag.Data) < 2 || tag.Data[0]>>4 != flv.SoundFormatAAC {
			return errors.New("invalid AAC FLV tag")
		}
		if tag.Data[1] == flv.AACSequenceHeader {
			if dashSource.slicer != nil {
				return errors.New("AAC header received after playback started")
			}
			dashSource.audioHeader = tag.Copy()
			return nil
		}
		if dashSource.slicer == nil {
			if dashSource.videoHeader == nil {
				return nil
			}
			if err := dashSource.createSlicer(); err != nil {
				return err
			}
		}
		return dashSource.slicer.AddAACFrame(tag.Data[2:], int64(tag.Timestamp))
	case flv.FlvTagVideo:
		if len(tag.Data) < 5 || tag.Data[0]&0xf != flv.CodecIDAVC {
			return errors.New("invalid AVC FLV tag")
		}
		if tag.Data[1] == flv.AVCHeader {
			if dashSource.slicer != nil {
				return errors.New("AVC header received after playback started")
			}
			dashSource.videoHeader = tag.Copy()
			return nil
		}
		if dashSource.slicer == nil {
			if err := dashSource.createSlicer(); err != nil {
				return err
			}
		}
		compositionTime := int32(uint32(tag.Data[2])<<24|uint32(tag.Data[3])<<16|uint32(tag.Data[4])<<8) >> 8
		return dashSource.slicer.AddH264Frame(tag.Data[5:], int64(tag.Timestamp), compositionTime)
	}
	return nil
}
