module github.com/mavioai/mavio/apps/desktop

go 1.27.5

require (
	connectrpc.com/connect/v2 v2.2.0
	github.com/ebitengine/purego v0.11.1
	github.com/egoist/mygo v1.0.0-beta.15
	github.com/mavioai/mavio/libs/client-rust/capi v0.0.0-00010101000000-000000000000
	github.com/mavioai/mavio/libs/design v0.0.0
	github.com/mavioai/mavio/libs/proto v0.0.0
	golang.org/x/net v0.59.0
	golang.org/x/text v0.43.0
	google.golang.org/protobuf v1.36.12
	rsc.io/qr v0.2.0
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.12-20260825204119-511051f7f437.2 // indirect
	github.com/cloudflare/circl v1.6.2 // indirect
	github.com/coder/websocket v1.8.15 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/image v0.46.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20261221170044-6871568f69e5 // indirect
)

replace github.com/mavioai/mavio/libs/design => ../../libs/design

replace github.com/mavioai/mavio/libs/client-rust/capi => ../../libs/client-rust/capi

replace github.com/mavioai/mavio/libs/proto => ../../libs/proto

replace github.com/egoist/mygo => github.com/mavioai/mygo v0.0.0-20261224172053-554d1423a524
