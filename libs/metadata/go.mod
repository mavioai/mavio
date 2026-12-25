module github.com/mavioai/mavio/libs/metadata

go 1.27.5

require (
	github.com/mavioai/mavio/libs/core v0.0.0
	github.com/tetratelabs/wazero v1.12.0
	github.com/wlynxg/chardet v1.0.5
	golang.org/x/text v0.42.0
)

require golang.org/x/sys v0.44.0 // indirect

replace github.com/mavioai/mavio/libs/core => ../core
