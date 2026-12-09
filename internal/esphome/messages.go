package esphome

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// ESPHome Native API message type IDs (api.proto).
const (
	MsgHelloRequest                    uint32 = 1
	MsgHelloResponse                   uint32 = 2
	MsgConnectRequest                  uint32 = 3
	MsgConnectResponse                 uint32 = 4
	MsgDisconnectRequest               uint32 = 5
	MsgDisconnectResponse              uint32 = 6
	MsgPingRequest                     uint32 = 7
	MsgPingResponse                    uint32 = 8
	MsgDeviceInfoRequest               uint32 = 9
	MsgDeviceInfoResponse              uint32 = 10
	MsgListEntitiesDoneResponse        uint32 = 19
	MsgListEntitiesRequest             uint32 = 20
	MsgListEntitiesMediaPlayerResponse uint32 = 63
	MsgMediaPlayerCommandRequest       uint32 = 65
	MsgSubscribeVoiceAssistantRequest  uint32 = 89
	MsgVoiceAssistantRequest           uint32 = 90
	MsgVoiceAssistantResponse          uint32 = 91
	MsgVoiceAssistantEventResponse     uint32 = 92
	MsgVoiceAssistantAudio             uint32 = 106
	MsgVoiceAssistantAnnounceRequest   uint32 = 119
	MsgVoiceAssistantAnnounceFinished  uint32 = 120
)

// SubscribeVoiceAssistant flags.
const (
	SubscribeVoiceAssistantNone     uint32 = 0
	SubscribeVoiceAssistantAPIAudio uint32 = 1 << 0
)

// VoiceAssistantEvent enum values for VoiceAssistantEventResponse (LED ring states).
const (
	VoiceEventError          uint32 = 0
	VoiceEventRunStart       uint32 = 1
	VoiceEventRunEnd         uint32 = 2
	VoiceEventSTTStart       uint32 = 3
	VoiceEventSTTEnd         uint32 = 4
	VoiceEventIntentStart    uint32 = 5
	VoiceEventIntentEnd      uint32 = 6
	VoiceEventTTSStart       uint32 = 7
	VoiceEventTTSEnd         uint32 = 8
	VoiceEventTTSStreamStart uint32 = 98
	VoiceEventTTSStreamEnd   uint32 = 99
	VoiceEventIntentProgress uint32 = 100
)

// MediaPlayerCommand enum values.
const (
	MediaPlayerCommandPlay   uint32 = 0
	MediaPlayerCommandPause  uint32 = 1
	MediaPlayerCommandStop   uint32 = 2
	MediaPlayerCommandMute   uint32 = 3
	MediaPlayerCommandUnmute uint32 = 4
)

// Minimal protobuf wire types.
const (
	wireVarint  uint64 = 0
	wireFixed64 uint64 = 1
	wireBytes   uint64 = 2
	wireFixed32 uint64 = 5
)

type wireField struct {
	num     uint32
	wtype   uint64
	varint  uint64
	fixed32 uint32
	bytes   []byte
}

func appendTag(dst []byte, fieldNum uint32, wtype uint64) []byte {
	return binary.AppendUvarint(dst, (uint64(fieldNum)<<3)|wtype)
}

func appendVarintField(dst []byte, fieldNum uint32, v uint64) []byte {
	dst = appendTag(dst, fieldNum, wireVarint)
	return binary.AppendUvarint(dst, v)
}

func appendBoolField(dst []byte, fieldNum uint32, v bool) []byte {
	if !v {
		return dst
	}
	return appendVarintField(dst, fieldNum, 1)
}

func appendStringField(dst []byte, fieldNum uint32, v string) []byte {
	if v == "" {
		return dst
	}
	return appendBytesField(dst, fieldNum, []byte(v))
}

func appendBytesField(dst []byte, fieldNum uint32, v []byte) []byte {
	if len(v) == 0 {
		return dst
	}
	dst = appendTag(dst, fieldNum, wireBytes)
	dst = binary.AppendUvarint(dst, uint64(len(v)))
	return append(dst, v...)
}

func appendFixed32Field(dst []byte, fieldNum, v uint32) []byte {
	if v == 0 {
		return dst
	}
	dst = appendTag(dst, fieldNum, wireFixed32)
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return append(dst, b[:]...)
}

func parseWireFields(data []byte) ([]wireField, error) {
	var fields []wireField
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, errors.New("esphome: invalid protobuf tag varint")
		}
		data = data[n:]
		num := uint32(tag >> 3)
		wtype := tag & 0x07
		f := wireField{num: num, wtype: wtype}
		switch wtype {
		case wireVarint:
			v, m := binary.Uvarint(data)
			if m <= 0 {
				return nil, errors.New("esphome: invalid protobuf varint value")
			}
			f.varint = v
			data = data[m:]
		case wireFixed64:
			if len(data) < 8 {
				return nil, errors.New("esphome: truncated fixed64 field")
			}
			data = data[8:]
		case wireBytes:
			l, m := binary.Uvarint(data)
			if m <= 0 {
				return nil, errors.New("esphome: invalid protobuf length delimiter")
			}
			data = data[m:]
			if uint64(len(data)) < l {
				return nil, fmt.Errorf("esphome: truncated bytes field (%d < %d)", len(data), l)
			}
			f.bytes = data[:l]
			data = data[l:]
		case wireFixed32:
			if len(data) < 4 {
				return nil, errors.New("esphome: truncated fixed32 field")
			}
			f.fixed32 = binary.LittleEndian.Uint32(data[:4])
			data = data[4:]
		default:
			return nil, fmt.Errorf("esphome: unsupported protobuf wire type %d", wtype)
		}
		fields = append(fields, f)
	}
	return fields, nil
}

// --- API Messages ---

type HelloRequest struct {
	ClientInfo      string
	APIVersionMajor uint32
	APIVersionMinor uint32
}

func (m HelloRequest) Encode() []byte {
	var out []byte
	out = appendStringField(out, 1, m.ClientInfo)
	if m.APIVersionMajor != 0 {
		out = appendVarintField(out, 2, uint64(m.APIVersionMajor))
	}
	if m.APIVersionMinor != 0 {
		out = appendVarintField(out, 3, uint64(m.APIVersionMinor))
	}
	return out
}

func DecodeHelloRequest(b []byte) (HelloRequest, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return HelloRequest{}, err
	}
	var out HelloRequest
	for _, f := range fields {
		switch f.num {
		case 1:
			out.ClientInfo = string(f.bytes)
		case 2:
			out.APIVersionMajor = uint32(f.varint)
		case 3:
			out.APIVersionMinor = uint32(f.varint)
		}
	}
	return out, nil
}

type HelloResponse struct {
	APIVersionMajor uint32
	APIVersionMinor uint32
	ServerInfo      string
	Name            string
}

func (m HelloResponse) Encode() []byte {
	var out []byte
	if m.APIVersionMajor != 0 {
		out = appendVarintField(out, 1, uint64(m.APIVersionMajor))
	}
	if m.APIVersionMinor != 0 {
		out = appendVarintField(out, 2, uint64(m.APIVersionMinor))
	}
	out = appendStringField(out, 3, m.ServerInfo)
	out = appendStringField(out, 4, m.Name)
	return out
}

func DecodeHelloResponse(b []byte) (HelloResponse, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return HelloResponse{}, err
	}
	var out HelloResponse
	for _, f := range fields {
		switch f.num {
		case 1:
			out.APIVersionMajor = uint32(f.varint)
		case 2:
			out.APIVersionMinor = uint32(f.varint)
		case 3:
			out.ServerInfo = string(f.bytes)
		case 4:
			out.Name = string(f.bytes)
		}
	}
	return out, nil
}

type ConnectRequest struct {
	Password string
}

func (m ConnectRequest) Encode() []byte {
	return appendStringField(nil, 1, m.Password)
}

func DecodeConnectRequest(b []byte) (ConnectRequest, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return ConnectRequest{}, err
	}
	var out ConnectRequest
	for _, f := range fields {
		if f.num == 1 {
			out.Password = string(f.bytes)
		}
	}
	return out, nil
}

type ConnectResponse struct {
	InvalidPassword bool
}

func (m ConnectResponse) Encode() []byte {
	return appendBoolField(nil, 1, m.InvalidPassword)
}

func DecodeConnectResponse(b []byte) (ConnectResponse, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return ConnectResponse{}, err
	}
	var out ConnectResponse
	for _, f := range fields {
		if f.num == 1 {
			out.InvalidPassword = f.varint != 0
		}
	}
	return out, nil
}

type DeviceInfoResponse struct {
	UsesPassword   bool
	Name           string
	MACAddress     string
	ESPHomeVersion string
	Model          string
	FriendlyName   string
}

func (m DeviceInfoResponse) Encode() []byte {
	var out []byte
	out = appendBoolField(out, 1, m.UsesPassword)
	out = appendStringField(out, 2, m.Name)
	out = appendStringField(out, 3, m.MACAddress)
	out = appendStringField(out, 4, m.ESPHomeVersion)
	out = appendStringField(out, 6, m.Model)
	out = appendStringField(out, 12, m.FriendlyName)
	return out
}

func DecodeDeviceInfoResponse(b []byte) (DeviceInfoResponse, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return DeviceInfoResponse{}, err
	}
	var out DeviceInfoResponse
	for _, f := range fields {
		switch f.num {
		case 1:
			out.UsesPassword = f.varint != 0
		case 2:
			out.Name = string(f.bytes)
		case 3:
			out.MACAddress = string(f.bytes)
		case 4:
			out.ESPHomeVersion = string(f.bytes)
		case 6:
			out.Model = string(f.bytes)
		case 12:
			out.FriendlyName = string(f.bytes)
		}
	}
	return out, nil
}

type ListEntitiesMediaPlayerResponse struct {
	ObjectID string
	Key      uint32
	Name     string
	UniqueID string
}

func (m ListEntitiesMediaPlayerResponse) Encode() []byte {
	var out []byte
	out = appendStringField(out, 1, m.ObjectID)
	out = appendFixed32Field(out, 2, m.Key)
	out = appendStringField(out, 3, m.Name)
	out = appendStringField(out, 4, m.UniqueID)
	return out
}

func DecodeListEntitiesMediaPlayerResponse(b []byte) (ListEntitiesMediaPlayerResponse, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return ListEntitiesMediaPlayerResponse{}, err
	}
	var out ListEntitiesMediaPlayerResponse
	for _, f := range fields {
		switch f.num {
		case 1:
			out.ObjectID = string(f.bytes)
		case 2:
			out.Key = f.fixed32
		case 3:
			out.Name = string(f.bytes)
		case 4:
			out.UniqueID = string(f.bytes)
		}
	}
	return out, nil
}

type MediaPlayerCommandRequest struct {
	Key             uint32
	HasCommand      bool
	Command         uint32
	HasMediaURL     bool
	MediaURL        string
	HasAnnouncement bool
	Announcement    bool
}

func (m MediaPlayerCommandRequest) Encode() []byte {
	var out []byte
	out = appendFixed32Field(out, 1, m.Key)
	if m.HasCommand {
		out = appendBoolField(out, 2, true)
		out = appendVarintField(out, 3, uint64(m.Command))
	}
	if m.HasMediaURL {
		out = appendBoolField(out, 6, true)
		out = appendStringField(out, 7, m.MediaURL)
	}
	if m.HasAnnouncement {
		out = appendBoolField(out, 8, true)
		out = appendBoolField(out, 9, m.Announcement)
	}
	return out
}

func DecodeMediaPlayerCommandRequest(b []byte) (MediaPlayerCommandRequest, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return MediaPlayerCommandRequest{}, err
	}
	var out MediaPlayerCommandRequest
	for _, f := range fields {
		switch f.num {
		case 1:
			out.Key = f.fixed32
		case 2:
			out.HasCommand = f.varint != 0
		case 3:
			out.Command = uint32(f.varint)
		case 6:
			out.HasMediaURL = f.varint != 0
		case 7:
			out.MediaURL = string(f.bytes)
		case 8:
			out.HasAnnouncement = f.varint != 0
		case 9:
			out.Announcement = f.varint != 0
		}
	}
	return out, nil
}

type SubscribeVoiceAssistantRequest struct {
	Subscribe bool
	Flags     uint32
}

func (m SubscribeVoiceAssistantRequest) Encode() []byte {
	var out []byte
	out = appendBoolField(out, 1, m.Subscribe)
	if m.Flags != 0 {
		out = appendVarintField(out, 2, uint64(m.Flags))
	}
	return out
}

func DecodeSubscribeVoiceAssistantRequest(b []byte) (SubscribeVoiceAssistantRequest, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return SubscribeVoiceAssistantRequest{}, err
	}
	var out SubscribeVoiceAssistantRequest
	for _, f := range fields {
		switch f.num {
		case 1:
			out.Subscribe = f.varint != 0
		case 2:
			out.Flags = uint32(f.varint)
		}
	}
	return out, nil
}

type VoiceAssistantAudioSettings struct {
	NoiseSuppressionLevel uint32
	AutoGain              uint32
	VolumeMultiplier      float32
}

type VoiceAssistantRequest struct {
	Start          bool
	ConversationID string
	Flags          uint32
	AudioSettings  VoiceAssistantAudioSettings
	WakeWordPhrase string
}

func (m VoiceAssistantRequest) Encode() []byte {
	var out []byte
	out = appendBoolField(out, 1, m.Start)
	out = appendStringField(out, 2, m.ConversationID)
	if m.Flags != 0 {
		out = appendVarintField(out, 3, uint64(m.Flags))
	}
	if m.WakeWordPhrase != "" {
		out = appendStringField(out, 5, m.WakeWordPhrase)
	}
	return out
}

func DecodeVoiceAssistantRequest(b []byte) (VoiceAssistantRequest, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return VoiceAssistantRequest{}, err
	}
	var out VoiceAssistantRequest
	for _, f := range fields {
		switch f.num {
		case 1:
			out.Start = f.varint != 0
		case 2:
			out.ConversationID = string(f.bytes)
		case 3:
			out.Flags = uint32(f.varint)
		case 4:
			sub, serr := parseWireFields(f.bytes)
			if serr == nil {
				for _, sf := range sub {
					switch sf.num {
					case 1:
						out.AudioSettings.NoiseSuppressionLevel = uint32(sf.varint)
					case 2:
						out.AudioSettings.AutoGain = uint32(sf.varint)
					case 3:
						out.AudioSettings.VolumeMultiplier = math.Float32frombits(sf.fixed32)
					}
				}
			}
		case 5:
			out.WakeWordPhrase = string(f.bytes)
		}
	}
	return out, nil
}

type VoiceAssistantResponse struct {
	Port  uint32
	Error bool
}

func (m VoiceAssistantResponse) Encode() []byte {
	var out []byte
	if m.Port != 0 {
		out = appendVarintField(out, 1, uint64(m.Port))
	}
	out = appendBoolField(out, 2, m.Error)
	return out
}

func DecodeVoiceAssistantResponse(b []byte) (VoiceAssistantResponse, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return VoiceAssistantResponse{}, err
	}
	var out VoiceAssistantResponse
	for _, f := range fields {
		switch f.num {
		case 1:
			out.Port = uint32(f.varint)
		case 2:
			out.Error = f.varint != 0
		}
	}
	return out, nil
}

type VoiceAssistantEventData struct {
	Name  string
	Value string
}

type VoiceAssistantEventResponse struct {
	EventType uint32
	Data      []VoiceAssistantEventData
}

func (m VoiceAssistantEventResponse) Encode() []byte {
	var out []byte
	// Encode field 1 explicitly even when 0 so VoiceEventError is unambiguous on the wire.
	out = appendVarintField(out, 1, uint64(m.EventType))
	for _, d := range m.Data {
		var item []byte
		item = appendStringField(item, 1, d.Name)
		item = appendStringField(item, 2, d.Value)
		out = appendTag(out, 2, wireBytes)
		out = binary.AppendUvarint(out, uint64(len(item)))
		out = append(out, item...)
	}
	return out
}

func DecodeVoiceAssistantEventResponse(b []byte) (VoiceAssistantEventResponse, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return VoiceAssistantEventResponse{}, err
	}
	var out VoiceAssistantEventResponse
	for _, f := range fields {
		switch f.num {
		case 1:
			out.EventType = uint32(f.varint)
		case 2:
			sub, serr := parseWireFields(f.bytes)
			if serr != nil {
				return VoiceAssistantEventResponse{}, serr
			}
			var item VoiceAssistantEventData
			for _, sf := range sub {
				switch sf.num {
				case 1:
					item.Name = string(sf.bytes)
				case 2:
					item.Value = string(sf.bytes)
				}
			}
			out.Data = append(out.Data, item)
		}
	}
	return out, nil
}

type VoiceAssistantAudio struct {
	Data []byte
	End  bool
}

func (m VoiceAssistantAudio) Encode() []byte {
	var out []byte
	out = appendBytesField(out, 1, m.Data)
	out = appendBoolField(out, 2, m.End)
	return out
}

func DecodeVoiceAssistantAudio(b []byte) (VoiceAssistantAudio, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return VoiceAssistantAudio{}, err
	}
	var out VoiceAssistantAudio
	for _, f := range fields {
		switch f.num {
		case 1:
			out.Data = append([]byte(nil), f.bytes...)
		case 2:
			out.End = f.varint != 0
		}
	}
	return out, nil
}

type VoiceAssistantAnnounceRequest struct {
	MediaID           string
	Text              string
	PreannounceMedia  string
	StartConversation bool
}

func (m VoiceAssistantAnnounceRequest) Encode() []byte {
	var out []byte
	out = appendStringField(out, 1, m.MediaID)
	out = appendStringField(out, 2, m.Text)
	out = appendStringField(out, 3, m.PreannounceMedia)
	out = appendBoolField(out, 4, m.StartConversation)
	return out
}

func DecodeVoiceAssistantAnnounceRequest(b []byte) (VoiceAssistantAnnounceRequest, error) {
	fields, err := parseWireFields(b)
	if err != nil {
		return VoiceAssistantAnnounceRequest{}, err
	}
	var out VoiceAssistantAnnounceRequest
	for _, f := range fields {
		switch f.num {
		case 1:
			out.MediaID = string(f.bytes)
		case 2:
			out.Text = string(f.bytes)
		case 3:
			out.PreannounceMedia = string(f.bytes)
		case 4:
			out.StartConversation = f.varint != 0
		}
	}
	return out, nil
}
