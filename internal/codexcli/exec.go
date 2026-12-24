package codexcli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Usage is the token usage of turn.completed. InputTokens includes CachedInputTokens.
type Usage struct {
	InputTokens       int64 `json:"input_tokens"`
	CachedInputTokens int64 `json:"cached_input_tokens"`
	OutputTokens      int64 `json:"output_tokens"`
	ReasoningTokens   int64 `json:"reasoning_output_tokens"`
}

// RunResult is what the JSON lines of one `codex exec --json` run said.
type RunResult struct {
	ThreadID string `json:"thread_id"`
	// Turns counts turn.completed events; Usage is their sum.
	Turns int   `json:"turns"`
	Usage Usage `json:"usage"`
	// Failed is true after turn.failed; Error is its message, else the last error event's.
	Failed bool   `json:"failed,omitempty"`
	Error  string `json:"error,omitempty"`
	// Response is the last agent message. It is printed, never stored.
	Response string `json:"-"`
}

type event struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Usage    *Usage `json:"usage"`
	Message  string `json:"message"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
	Item *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
}

// ErrNoEvents means the output had no codex event at all.
var ErrNoEvents = errors.New("codex printed no JSON events")

// ParseExec reads the JSON lines of `codex exec --json`. Lines that are not events and event
// types it does not know are skipped. A torn last line is ignored.
func ParseExec(r io.Reader) (RunResult, error) {
	var res RunResult
	seen := false
	rd := bufio.NewReader(r)
	for {
		line, err := rd.ReadBytes('\n')
		var e event
		if b := bytes.TrimSpace(line); len(b) > 0 && json.Unmarshal(b, &e) == nil && e.Type != "" {
			seen = true
			switch e.Type {
			case "thread.started":
				res.ThreadID = e.ThreadID
			case "turn.started":
				res.Failed = false
			case "turn.completed":
				res.Turns++
				if u := e.Usage; u != nil {
					res.Usage.InputTokens += u.InputTokens
					res.Usage.CachedInputTokens += u.CachedInputTokens
					res.Usage.OutputTokens += u.OutputTokens
					res.Usage.ReasoningTokens += u.ReasoningTokens
				}
			case "turn.failed":
				res.Failed, res.Response = true, ""
				if e.Error != nil {
					res.Error = e.Error.Message
				}
			case "error":
				res.Error = e.Message
			case "item.completed":
				if e.Item != nil && e.Item.Type == "agent_message" {
					res.Response = e.Item.Text
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return res, err
		}
	}
	if !seen {
		return res, ErrNoEvents
	}
	return res, nil
}
