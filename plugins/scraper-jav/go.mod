module github.com/mavioai/mavio/plugins/scraper-jav

go 1.27.5

require (
	connectrpc.com/connect/v2 v2.2.0
	github.com/mavioai/mavio/libs/core v0.0.0
	github.com/mavioai/mavio/libs/jav v0.0.0
	github.com/mavioai/mavio/libs/plugin v0.0.0-00010101000000-000000000000
	github.com/mavioai/mavio/libs/proto v0.1.0
	golang.org/x/net v0.63.0
	golang.org/x/text v0.44.0
	google.golang.org/protobuf v1.36.12
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.12-20260825204119-511051f7f437.2 // indirect
	github.com/coder/websocket v1.8.15 // indirect
	github.com/dlclark/regexp2 v1.12.0 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
)

replace github.com/mavioai/mavio/libs/core => ../../libs/core

replace github.com/mavioai/mavio/libs/jav => ../../libs/jav

replace github.com/mavioai/mavio/libs/plugin => ../../libs/plugin

replace github.com/mavioai/mavio/libs/proto => ../../libs/proto
