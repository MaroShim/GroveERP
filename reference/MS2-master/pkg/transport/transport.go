package transport

import (
	"fmt"

	"connectrpc.com/connect"
	"github.com/bytedance/sonic"
	"google.golang.org/protobuf/proto"
)

// Codec name constants
const (
	CodecJSON     = "json"
	CodecProtobuf = "protobuf"
)

// Protocol defines the communication protocol.
type Protocol string

const (
	JSON     Protocol = "json"
	PROTOBUF Protocol = "protobuf"
)

// Encoder handles data serialization.
type Encoder interface {
	Encode(v interface{}) ([]byte, error)
	Decode(data []byte, v interface{}) error
}

// JSONEncoder implements Encoder and connect.Codec for JSON using Sonic.
type JSONEncoder struct{}

func (e JSONEncoder) Name() string { return CodecJSON }

func (e JSONEncoder) Encode(v interface{}) ([]byte, error) {
	return sonic.Marshal(v)
}

func (e JSONEncoder) Decode(data []byte, v interface{}) error {
	return sonic.Unmarshal(data, v)
}

func (e JSONEncoder) Marshal(v any) ([]byte, error) {
	return sonic.Marshal(v)
}

func (e JSONEncoder) Unmarshal(data []byte, v any) error {
	return sonic.Unmarshal(data, v)
}

// ProtobufEncoder implements Encoder and connect.Codec for Protobuf.
type ProtobufEncoder struct{}

func (e ProtobufEncoder) Name() string { return CodecProtobuf }

func (e ProtobufEncoder) Encode(v interface{}) ([]byte, error) {
	msg, ok := v.(proto.Message)
	if !ok {
		return nil, fmt.Errorf("value is not a proto.Message")
	}
	return proto.Marshal(msg)
}

func (e ProtobufEncoder) Decode(data []byte, v interface{}) error {
	msg, ok := v.(proto.Message)
	if !ok {
		return fmt.Errorf("value is not a proto.Message")
	}
	return proto.Unmarshal(data, msg)
}

func (e ProtobufEncoder) Marshal(v any) ([]byte, error) {
	msg, ok := v.(proto.Message)
	if !ok {
		return nil, fmt.Errorf("value is not a proto.Message")
	}
	return proto.Marshal(msg)
}

func (e ProtobufEncoder) Unmarshal(data []byte, v any) error {
	msg, ok := v.(proto.Message)
	if !ok {
		return fmt.Errorf("value is not a proto.Message")
	}
	return proto.Unmarshal(data, msg)
}

// GetEncoder returns the appropriate encoder for the protocol.
func GetEncoder(p Protocol) (Encoder, error) {
	switch p {
	case JSON:
		return JSONEncoder{}, nil
	case PROTOBUF:
		return ProtobufEncoder{}, nil
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", p)
	}
}

func StandardHandlerOptions() []connect.HandlerOption {
	return []connect.HandlerOption{
		connect.WithCodec(ProtobufEncoder{}),
		connect.WithCodec(JSONEncoder{}),
	}
}


