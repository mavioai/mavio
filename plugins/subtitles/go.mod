module github.com/mavioai/mavio/plugins/subtitles

go 1.27.5

require (
	connectrpc.com/connect/v2 v2.2.0
	github.com/andybalholm/cascadia v1.3.4
	github.com/bodgit/sevenzip v1.6.5
	github.com/mavioai/mavio/libs/jav v0.0.0
	github.com/mavioai/mavio/libs/plugin v0.0.0
	github.com/mavioai/mavio/libs/proto v0.1.0
	github.com/mavioai/mavio/libs/release v0.0.0
	github.com/nwaples/rardecode/v2 v2.4.5
	github.com/ulikunitz/xz v0.5.15
	go.yaml.in/yaml/v3 v3.0.5
	golang.org/x/net v0.61.0
	golang.org/x/text v0.43.0
	google.golang.org/protobuf v1.36.12
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.12-20260825204119-511051f7f437.2 // indirect
	github.com/andybalholm/brotli v1.2.2 // indirect
	github.com/bodgit/plumbing v1.3.0 // indirect
	github.com/bodgit/windows v1.0.1 // indirect
	github.com/coder/websocket v1.8.15 // indirect
	github.com/dlclark/regexp2 v1.12.0 // indirect
	github.com/hashicorp/golang-lru/v2 v2.0.7 // indirect
	github.com/klauspost/compress v1.19.0 // indirect
	github.com/mavioai/mavio/libs/core v0.0.0 // indirect
	github.com/pierrec/lz4/v4 v4.1.27 // indirect
	github.com/spf13/afero v1.15.0 // indirect
	github.com/stangelandcl/ppmd v0.1.1 // indirect
	go4.org v0.0.0-20260112195520-a5071408f32f // indirect
)

replace github.com/mavioai/mavio/libs/plugin => ../../libs/plugin

replace github.com/mavioai/mavio/libs/proto => ../../libs/proto

replace github.com/mavioai/mavio/libs/release => ../../libs/release

replace github.com/mavioai/mavio/libs/jav => ../../libs/jav

replace github.com/mavioai/mavio/libs/core => ../../libs/core
