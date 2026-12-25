// The session protocol's messages on the WebSocket, as Pipego frames.

package main

import (
	"encoding/json"
	"log/slog"

	"github.com/greatacademy/pipego/frames"
	"github.com/greatacademy/pipego/transports/websocket"
)

const (
	// inputSampleRate is the rate of the microphone's PCM the client sends.
	inputSampleRate = 16000
	// outputSampleRate is the rate of the answer's PCM the client plays.
	outputSampleRate = 24000
)

// mavioSerializer encodes/decodes Mavio's voice session WebSocket protocol:
// binary messages are mono 16-bit little-endian PCM (16 kHz in, 24 kHz out),
// text messages are JSON events with a string "type" field.
type mavioSerializer struct {
	log *slog.Logger
}

var _ websocket.FrameSerializer = (*mavioSerializer)(nil)

func (s *mavioSerializer) Serialize(frame frames.Frame) ([]byte, bool, bool, error) {
	switch f := frame.(type) {
	case *frames.OutputAudioRawFrame:
		if len(f.Audio) == 0 {
			return nil, false, false, nil
		}
		return f.Audio, true, true, nil
	case *frames.TTSAudioRawFrame:
		if len(f.Audio) == 0 {
			return nil, false, false, nil
		}
		return f.Audio, true, true, nil
	case *frames.InterruptionFrame:
		data, err := json.Marshal(map[string]any{"type": "interrupt"})
		return data, false, true, err
	case *frames.TransportMessageUrgentFrame:
		data, err := json.Marshal(f.Message)
		return data, false, true, err
	case *frames.TransportMessageFrame:
		data, err := json.Marshal(f.Message)
		return data, false, true, err
	default:
		return nil, false, false, nil
	}
}

func (s *mavioSerializer) Deserialize(payload []byte, binary bool) (frames.Frame, error) {
	if binary {
		return frames.NewInputAudioRawFrame(payload, inputSampleRate, 1), nil
	}
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		if s.log != nil {
			s.log.Warn("voice session: a text message is not JSON")
		}
		return nil, nil
	}
	if _, ok := msg["type"].(string); !ok {
		if s.log != nil {
			s.log.Warn("voice session: a message has no type")
		}
		return nil, nil
	}
	return frames.NewTransportMessageFrame(msg), nil
}
