// Package strictjson makes a service refuse JSON with fields it does not know.
// By default they would be dropped, and a request could be answered as if it
// had asked for something else.
package strictjson

import (
	"fmt"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Handler returns the option that makes a service strict.
func Handler() connect.HandlerOption {
	return connect.WithHandlerOptions(
		connect.WithCodec(codec("json")),
		connect.WithCodec(codec("json; charset=utf-8")),
	)
}

// codec reads and writes JSON under the name by which requests ask for it.
type codec string

func (c codec) Name() string { return string(c) }

func (codec) Marshal(message any) ([]byte, error) {
	m, ok := message.(proto.Message)
	if !ok {
		return nil, fmt.Errorf("%T is not a protobuf message", message)
	}
	return protojson.Marshal(m)
}

func (codec) Unmarshal(text []byte, message any) error {
	m, ok := message.(proto.Message)
	if !ok {
		return fmt.Errorf("%T is not a protobuf message", message)
	}
	return protojson.Unmarshal(text, m)
}
