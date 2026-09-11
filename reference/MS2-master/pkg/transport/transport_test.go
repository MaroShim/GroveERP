package transport

import (
	eventsv1 "ms2/internal/gen/proto/events/v1"
	"testing"
)

func TestJSONEncoder(t *testing.T) {
	encoder := JSONEncoder{}

	t.Run("Name", func(t *testing.T) {
		if encoder.Name() != "json" {
			t.Errorf("expected json, got %s", encoder.Name())
		}
	})

	t.Run("Marshal/Unmarshal", func(t *testing.T) {
		type TestData struct {
			Name string `json:"name"`
		}
		data := TestData{Name: "test"}

		bytes, err := encoder.Marshal(data)
		if err != nil {
			t.Fatalf("failed to marshal: %v", err)
		}

		var result TestData
		err = encoder.Unmarshal(bytes, &result)
		if err != nil {
			t.Fatalf("failed to unmarshal: %v", err)
		}

		if result.Name != data.Name {
			t.Errorf("expected %s, got %s", data.Name, result.Name)
		}
	})
}

func TestProtobufEncoder(t *testing.T) {
	encoder := ProtobufEncoder{}

	t.Run("Name", func(t *testing.T) {
		if encoder.Name() != "protobuf" {
			t.Errorf("expected protobuf, got %s", encoder.Name())
		}
	})

	t.Run("Encode/Decode", func(t *testing.T) {
		msg := &eventsv1.UserRegistered{
			UserId: "123",
			Email:  "test@example.com",
			Name:   "Test User",
		}

		bytes, err := encoder.Encode(msg)
		if err != nil {
			t.Fatalf("failed to encode: %v", err)
		}

		result := &eventsv1.UserRegistered{}
		err = encoder.Decode(bytes, result)
		if err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if result.UserId != msg.UserId || result.Email != msg.Email || result.Name != msg.Name {
			t.Errorf("expected %+v, got %+v", msg, result)
		}
	})

	t.Run("InvalidType", func(t *testing.T) {
		_, err := encoder.Encode("not a proto message")
		if err == nil {
			t.Error("expected error for non-proto message encoding")
		}

		err = encoder.Decode([]byte{}, "not a proto message")
		if err == nil {
			t.Error("expected error for non-proto message decoding")
		}
	})
}

func TestStandardHandlerOptions(t *testing.T) {
	opts := StandardHandlerOptions()
	if len(opts) != 2 {
		t.Errorf("expected 2 options (Protobuf, JSON), got %d", len(opts))
	}
}
