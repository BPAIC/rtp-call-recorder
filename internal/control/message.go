package control

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	cmdRecordStartRequest  = "RecordStartRequest"
	cmdRecordStartResponse = "RecordStartResponse"
	cmdRecordStopRequest   = "RecordStopRequest"
	cmdRecordStopResponse  = "RecordStopResponse"
)

type Message struct {
	Cmd          string
	ID           string
	RemoteNumber string
	RemoteName   string
	LocalNumber  string
	LocalName    string
	Dir          string
	Result       string
	Reason       string
	Server       string
	Port         int
	Device       string
	Codec        string
}

func ParseMessage(raw string) (Message, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Message{}, fmt.Errorf("empty message")
	}

	msg := Message{}
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}

		switch key {
		case "cmd":
			msg.Cmd = value
		case "id":
			msg.ID = value
		case "remote_number":
			msg.RemoteNumber = value
		case "remote_name":
			msg.RemoteName = value
		case "local_number":
			msg.LocalNumber = value
		case "local_name":
			msg.LocalName = value
		case "dir":
			msg.Dir = value
		case "result":
			msg.Result = value
		case "reason":
			msg.Reason = value
		case "server":
			msg.Server = value
		case "port":
			if value != "" {
				port, err := strconv.Atoi(value)
				if err != nil {
					return Message{}, fmt.Errorf("invalid port %q", value)
				}
				msg.Port = port
			}
		case "device":
			msg.Device = value
		case "codec":
			msg.Codec = value
		}
	}

	if msg.Cmd == "" {
		return Message{}, fmt.Errorf("missing cmd")
	}
	if msg.ID == "" {
		return Message{}, fmt.Errorf("missing id")
	}

	return msg, nil
}

func (m Message) StartResponse(result, reason, server string, port int) string {
	return fmt.Sprintf("cmd=%s&id=%s&result=%s&reason=%s&server=%s&port=%d",
		cmdRecordStartResponse, m.ID, result, reason, server, port)
}

func (m Message) StopResponse(result string) string {
	return fmt.Sprintf("cmd=%s&id=%s&result=%s", cmdRecordStopResponse, m.ID, result)
}

func (m Message) StopRequest(reason string) string {
	return fmt.Sprintf("cmd=%s&id=%s&remote_number=%s&remote_name=%s&local_number=%s&local_name=%s&reason=%s",
		cmdRecordStopRequest, m.ID, m.RemoteNumber, m.RemoteName, m.LocalNumber, m.LocalName, reason)
}
