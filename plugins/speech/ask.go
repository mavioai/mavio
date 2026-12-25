// A client of the server's AssistantService.Ask, SteerAsk and AbortAsk over
// Connect's JSON streaming protocol.

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"net/http"
	"strings"
)

const (
	assistantServicePath = "/mavio.assistant.v1.AssistantService/"
	connectEndStreamFlag = 0x02
)

// askError is a failed AssistantService call with its Connect code and message.
type askError struct {
	code    string
	message string
}

func (e *askError) Error() string {
	if e.message != "" {
		return e.code + ": " + e.message
	}
	return e.code
}

// asker abstracts AssistantService calls for MavioAssistant and tests.
type asker interface {
	ask(ctx context.Context, request map[string]any) iter.Seq2[map[string]any, error]
	steer(ctx context.Context, runID, text string) error
	abort(ctx context.Context, runID string) error
	close() error
}

// askClient calls Ask, SteerAsk and AbortAsk over Connect JSON streaming with
// the session token in Mavio-Voice-Session.
type askClient struct {
	url     string
	headers map[string]string
	http    *http.Client
}

func newAskClient(baseURL string, client *http.Client, headers map[string]string) *askClient {
	if client == nil {
		client = &http.Client{}
	}
	return &askClient{
		url:     strings.TrimRight(baseURL, "/") + assistantServicePath,
		headers: maps.Clone(headers),
		http:    client,
	}
}

func (c *askClient) close() error { return nil }

func (c *askClient) ask(ctx context.Context, request map[string]any) iter.Seq2[map[string]any, error] {
	return func(yield func(map[string]any, error) bool) {
		body, err := json.Marshal(request)
		if err != nil {
			yield(nil, err)
			return
		}
		var env [5]byte
		env[0] = 0
		binary.BigEndian.PutUint32(env[1:5], uint32(len(body)))
		payload := append(env[:], body...)

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"Ask", bytes.NewReader(payload))
		if err != nil {
			yield(nil, err)
			return
		}
		req.Header.Set("Content-Type", "application/connect+json")
		req.Header.Set("Connect-Protocol-Version", "1")
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}

		resp, err := c.http.Do(req)
		if err != nil {
			yield(nil, err)
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			yield(nil, parseConnectError(resp.StatusCode, raw))
			return
		}

		var header [5]byte
		for {
			_, err := io.ReadFull(resp.Body, header[:])
			if err != nil {
				if errors.Is(err, io.EOF) {
					yield(nil, &askError{code: "unavailable", message: "the stream ended without its end"})
					return
				}
				yield(nil, err)
				return
			}
			flags := header[0]
			size := binary.BigEndian.Uint32(header[1:5])
			msgBuf := make([]byte, size)
			if _, err := io.ReadFull(resp.Body, msgBuf); err != nil {
				yield(nil, err)
				return
			}
			var msg map[string]any
			if len(msgBuf) > 0 {
				if err := json.Unmarshal(msgBuf, &msg); err != nil {
					yield(nil, err)
					return
				}
			} else {
				msg = map[string]any{}
			}
			if flags&connectEndStreamFlag != 0 {
				if errObj, ok := msg["error"].(map[string]any); ok && errObj != nil {
					code, _ := errObj["code"].(string)
					if code == "" {
						code = "unknown"
					}
					message, _ := errObj["message"].(string)
					yield(nil, &askError{code: code, message: message})
				}
				return
			}
			if !yield(msg, nil) {
				return
			}
		}
	}
}

func (c *askClient) steer(ctx context.Context, runID, text string) error {
	return c.unary(ctx, "SteerAsk", map[string]any{"runId": runID, "text": text})
}

func (c *askClient) abort(ctx context.Context, runID string) error {
	return c.unary(ctx, "AbortAsk", map[string]any{"runId": runID})
}

func (c *askClient) unary(ctx context.Context, method string, request map[string]any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return parseConnectError(resp.StatusCode, raw)
	}
	return nil
}

func parseConnectError(status int, raw []byte) *askError {
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err == nil {
		code, _ := parsed["code"].(string)
		if code == "" {
			code = fmt.Sprintf("%d", status)
		}
		message, _ := parsed["message"].(string)
		return &askError{code: code, message: message}
	}
	return &askError{code: fmt.Sprintf("%d", status), message: strings.TrimSpace(string(raw))}
}
