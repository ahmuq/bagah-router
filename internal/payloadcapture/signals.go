package payloadcapture

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Signals counts the object types a drawer summarises: tool calls, images
// and attachments found in the kept bodies.
type Signals struct {
	ToolCalls   int `json:"toolCalls"`
	Images      int `json:"images"`
	Attachments int `json:"attachments"`
}

// CountSignals walks the kept bodies for the summary counters. Parsed JSON
// trees cannot cycle, so a depth bound is the only guard a walk needs. A body
// that never parses still appears in the drawer — only its counts read zero.
func CountSignals(bodies [][]byte) Signals {
	var s Signals
	for _, body := range bodies {
		var decoded any
		if err := json.Unmarshal(bytes.TrimSpace(body), &decoded); err != nil || decoded == nil {
			continue
		}
		visitSignal(0, decoded, &s)
	}
	return s
}

// visitSignal applies the reference key vocabulary to one value. The type
// names and keys mirror Cartethyia's payloadSignals walk so the drawer
// renders identical counts on both runtimes.
func visitSignal(depth int, value any, s *Signals) {
	if depth > 8 {
		return
	}
	switch v := value.(type) {
	case map[string]any:
		countRecordSignals(v, s)
		for _, child := range v {
			visitSignal(depth+1, child, s)
		}
	case []any:
		for _, item := range v {
			visitSignal(depth+1, item, s)
		}
	}
}

func countRecordSignals(record map[string]any, s *Signals) {
	typeName, _ := record["type"].(string)
	typeName = strings.ToLower(typeName)
	switch {
	case typeName == "tool_call" || typeName == "tool_use" || typeName == "function_call":
		s.ToolCalls++
	case typeName == "image" || typeName == "input_image" || typeName == "output_image":
		s.Images++
	case typeName == "file" || typeName == "document" || typeName == "attachment":
		s.Attachments++
	}
	for key, child := range record {
		switch strings.ToLower(key) {
		case "tool_calls", "toolcalls":
			if arr, ok := child.([]any); ok {
				s.ToolCalls += len(arr)
			}
		case "attachments", "files":
			if arr, ok := child.([]any); ok {
				s.Attachments += len(arr)
			}
		case "image_url", "input_image", "output_image":
			// An explicit image-typed node was already counted above; the
			// bare key form counts once so a URL field is not read twice.
			if !strings.Contains(typeName, "image") && child != nil {
				s.Images++
			}
		}
	}
}
