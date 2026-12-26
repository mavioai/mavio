module github.com/mavioai/mavio/plugins/speech

go 1.27.5

require (
	connectrpc.com/connect/v2 v2.2.0
	github.com/anyascii/go v0.3.3
	github.com/coder/websocket v1.8.17
	github.com/ebitengine/purego v0.11.3
	github.com/greatacademy/pipego v0.3.1
	github.com/greatacademy/pipego/dsp v0.3.1
	github.com/greatacademy/pipego/smartturn v0.3.1
	github.com/mavioai/mavio/libs/plugin v0.0.0
	github.com/mavioai/mavio/libs/proto v0.1.0
	golang.org/x/text v0.41.0
	google.golang.org/protobuf v1.36.12
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.12-20260825204119-511051f7f437.2 // indirect
	github.com/tetratelabs/wazero v1.12.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

replace github.com/mavioai/mavio/libs/plugin => ../../libs/plugin

replace github.com/mavioai/mavio/libs/proto => ../../libs/proto
