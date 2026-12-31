module github.com/mavioai/mavio/plugins/photo-analysis

go 1.27.5

require (
	connectrpc.com/connect/v2 v2.2.0
	github.com/ebitengine/purego v0.10.0
	github.com/mavioai/mavio/libs/plugin v0.0.0
	github.com/mavioai/mavio/libs/proto v0.1.0
	golang.org/x/image v0.46.0
	google.golang.org/protobuf v1.36.12
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.12-20260825204119-511051f7f437.2 // indirect
	github.com/coder/websocket v1.8.15 // indirect
)

replace github.com/mavioai/mavio/libs/plugin => ../../libs/plugin

replace github.com/mavioai/mavio/libs/proto => ../../libs/proto
