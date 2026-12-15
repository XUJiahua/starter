package main

import (
	"strings"
	"testing"
)

func TestCommandOptionsDoNotEchoUntrustedArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"run"}, {"register", "-config", "missing"}, {"run", "-secret=do-not-echo"}} {
		e := run(args)
		if e == nil || strings.Contains(e.Error(), "do-not-echo") {
			t.Fatal("invalid command accepted or echoed argument")
		}
	}
}

func TestServiceCommandRefusesUnknownOptionsWithoutEchoOrHostActions(t *testing.T) {
	for _, args := range [][]string{
		{"service-status", "-instance", "../do-not-echo"},
		{"service-install", "-instance", "../do-not-echo", "-approve-local-acl"},
		{"service-status", "-enrollment-file", "do-not-echo"},
		{"service-clean-preparation", "-instance", "../do-not-echo", "-slot", "invalid"},
		{"service-unknown", "-config", "do-not-echo"},
	} {
		var output strings.Builder
		err := serviceCommand(args, &output)
		if err == nil || strings.Contains(err.Error(), "do-not-echo") || strings.Contains(output.String(), "do-not-echo") {
			t.Fatal("service option accepted or reflected sensitive caller input")
		}
	}
}
