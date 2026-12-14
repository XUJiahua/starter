package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os/signal"
	"syscall"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edgeservice"
)

func serviceCommand(args []string, output io.Writer) error {
	if len(args) == 0 {
		return errors.New("invalid local service command")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	instance := fs.String("instance", "", "canonical agent ID")
	version := fs.Int64("version", 0, "exact current local installation version; zero only for a new unit")
	config := fs.String("config", "", "nonsecret prepared configuration")
	ca := fs.String("ca-file", "", "explicit trusted control CA bundle")
	sha := fs.String("binary-sha256", "", "approved release executable SHA256")
	approve := fs.Bool("approve-local-acl", false, "explicit local operator approval of configuration/ACL")
	material := fs.String("enrollment-file", "", "private one-time material")
	slot := fs.String("slot", "", "exact inactive unpublished preparation UUID")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 {
		return errors.New("invalid local service options")
	}
	mode := args[0]
	valid := true
	fs.Visit(func(f *flag.Flag) {
		allowed := f.Name == "instance" || f.Name == "version"
		if mode == "service-clean-preparation" {
			allowed = f.Name == "instance" || f.Name == "slot"
		}
		if mode == "service-install" {
			allowed = allowed || f.Name == "config" || f.Name == "ca-file" || f.Name == "binary-sha256" || f.Name == "approve-local-acl"
		}
		if mode == "service-register" {
			allowed = allowed || f.Name == "enrollment-file"
		}
		if !allowed {
			valid = false
		}
	})
	if !valid {
		return errors.New("invalid local service options")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	var result edgeservice.Result
	var err error
	switch mode {
	case "service-install":
		result, err = edgeservice.Install(ctx, edgeservice.InstallInput{InstanceID: *instance, ConfigFile: *config, CAFile: *ca, BinarySHA256: *sha, ExpectedVersion: *version, ApproveLocalACL: *approve})
	case "service-status":
		result, err = edgeservice.Inspect(ctx, *instance)
	case "service-register":
		result, err = edgeservice.Enroll(ctx, *instance, *material, *version)
	case "service-clean-preparation":
		result, err = edgeservice.CleanPreparation(ctx, *instance, *slot)
	case "service-start", "service-stop", "service-restart", "service-uninstall":
		result, err = edgeservice.Action(ctx, *instance, mode[len("service-"):], *version)
	default:
		return errors.New("invalid local service command")
	}
	if encodeErr := json.NewEncoder(output).Encode(result); encodeErr != nil {
		return errors.New("local service output unavailable")
	}
	return err
}
