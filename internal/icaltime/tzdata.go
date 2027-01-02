package icaltime

import _ "embed"

//go:embed testdata/zoneinfo.zip
var zoneinfoZIP []byte

//go:generate go run ../gen/tzdata
