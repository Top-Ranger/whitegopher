package icaltime

//go:generate go run ../gen/windowszones

func windowsZoneDefault(name string) (string, bool) {
	target, ok := windowsZoneDefaults[name]
	return target, ok
}
