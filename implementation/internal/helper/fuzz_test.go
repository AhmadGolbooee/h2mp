package helper

import (
	"encoding/json"
	"testing"
)

func FuzzDecodeStrictFrame(f *testing.F) {
	f.Add([]byte(`{"id":"r1","op":"ping","params":{}}`))
	f.Add([]byte(`{"id":"r1","op":"status.get","params":{"instance":"node-1"}}`))
	f.Add([]byte(`{"id":"r1","op":"exec","params":{"argv":["/bin/sh"]}}`))
	f.Add([]byte(`{"id":"r1","id":"r2","op":"ping","params":{}}`))
	f.Add([]byte{0xff, 0xfe, 0x00})
	f.Fuzz(func(t *testing.T, data []byte) {
		req, rpcError := decodeStrictFrame(data, DefaultMaxDepth)
		if rpcError == nil {
			if req.ID == "" || !knownOps[req.Op] {
				t.Fatalf("accepted invalid request: %+v", req)
			}
			if req.Params == nil {
				t.Fatalf("accepted nil params")
			}
		}
	})
}

func FuzzFirewallRules(f *testing.F) {
	f.Add([]byte(`{"chains":[{"name":"input","type":"filter","hook":"input","priority":0,"rules":[{"protocol":"tcp","destination_port":443,"action":"accept"}]}]}`))
	f.Add([]byte(`{"chains":[]}`))
	f.Add([]byte(`{"chains":[{"name":"x","type":"nat","hook":"input"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var rules FirewallRules
		if err := json.Unmarshal(data, &rules); err != nil {
			return
		}
		_, _ = compileFirewallRules(rules)
	})
}
