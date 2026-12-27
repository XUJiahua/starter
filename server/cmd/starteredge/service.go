package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os/signal"
	"syscall"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edgeservice"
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
	sha := fs.String("binary-sha256", "", "approved release executable SHA256")
	discard := fs.Bool("approve-discard-previous", false, "explicit exact unused previous slot retirement")
	approve := fs.Bool("approve-local-acl", false, "explicit local operator approval of configuration/ACL")
	origin := fs.String("control-origin", "", "exact approved HTTPS control origin")
	pipe := fs.Bool("code-stdin", false, "read a single code from a private pipe")
	slot := fs.String("slot", "", "exact noncurrent local slot UUID")
	operation := fs.String("operation", "", "canonical local upgrade operation UUID")
	journalVersion := fs.Int64("journal-version", 0, "exact inspected upgrade journal version")
	bundle := fs.String("bundle-dir", "", "complete approved local release bundle")
	build := fs.String("build-id", "", "exact approved candidate build UUID")
	catalogRevision := fs.Int64("catalog-revision", 0, "expected current control catalogue revision")
	catalogDigest := fs.String("catalog-digest", "", "expected current control catalogue digest")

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
			allowed = allowed || f.Name == "config" || f.Name == "binary-sha256" || f.Name == "approve-local-acl"
		}
		if mode == "service-register" {
			allowed = f.Name == "instance" || f.Name == "control-origin" || f.Name == "code-stdin"
		}
		switch mode {
		case "service-adopt-layout":
			allowed = f.Name == "instance" || f.Name == "version" || f.Name == "operation" || f.Name == "binary-sha256" || f.Name == "approve-local-acl"
		case "service-stage":
			allowed = f.Name == "instance" || f.Name == "version" || f.Name == "operation" || f.Name == "journal-version" || f.Name == "bundle-dir" || f.Name == "build-id" || f.Name == "binary-sha256" || f.Name == "catalog-revision" || f.Name == "catalog-digest"
		case "service-stage-resume":
			allowed = f.Name == "instance" || f.Name == "version" || f.Name == "operation" || f.Name == "journal-version" || f.Name == "bundle-dir" || f.Name == "binary-sha256"
		case "service-discard-previous":
			allowed = f.Name == "instance" || f.Name == "version" || f.Name == "operation" || f.Name == "journal-version" || f.Name == "slot" || f.Name == "binary-sha256" || f.Name == "approve-discard-previous"
		case "service-switch", "service-rollback":
			allowed = f.Name == "instance" || f.Name == "version" || f.Name == "operation" || f.Name == "journal-version" || f.Name == "catalog-revision" || f.Name == "catalog-digest"
		case "service-cancel-stage", "service-upgrade-recover":
			allowed = f.Name == "instance" || f.Name == "version" || f.Name == "operation" || f.Name == "journal-version"
		case "service-upgrade-status":
			allowed = f.Name == "instance"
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
	case "service-stage-resume", "service-discard-previous", "service-adopt-layout", "service-stage", "service-switch", "service-rollback", "service-cancel-stage", "service-upgrade-recover", "service-upgrade-status":
		verb := map[string]string{"service-stage-resume": "stage-resume", "service-discard-previous": "discard-previous", "service-adopt-layout": "adopt", "service-stage": "stage", "service-switch": "switch", "service-rollback": "rollback", "service-cancel-stage": "cancel-stage", "service-upgrade-recover": "recover", "service-upgrade-status": "status"}[mode]
		result, err = edgeservice.Upgrade(ctx, verb, edgeservice.UpgradeInput{InstanceID: *instance, OperationID: *operation, ExpectedVersion: *version, JournalVersion: *journalVersion, BundleDirectory: *bundle, BuildID: *build, BinarySHA256: *sha, CatalogRevision: *catalogRevision, CatalogDigest: *catalogDigest, ApproveLocalACL: *approve, SlotID: *slot, ApproveDiscardPrevious: *discard})
	case "service-install":
		result, err = edgeservice.Install(ctx, edgeservice.InstallInput{InstanceID: *instance, ConfigFile: *config, BinarySHA256: *sha, ExpectedVersion: *version, ApproveLocalACL: *approve})
	case "service-status":
		result, err = edgeservice.Inspect(ctx, *instance)
	case "service-register":
		result, err = edgeservice.Enroll(ctx, *instance, *origin, func(input context.Context) ([]byte, error) { return readCode(input, *instance, *origin, *pipe) })
		if err == nil && !*pipe {
			registrationStored()
		}
	case "service-clean-preparation":
		result, err = edgeservice.CleanPreparation(ctx, *instance, *slot)
	case "service-start", "service-stop", "service-restart", "service-uninstall":
		result, err = edgeservice.Action(ctx, *instance, mode[len("service-"):], *version)
	default:
		return errors.New("invalid local service command")
	}
	if encodeErr := json.NewEncoder(output).Encode(result); encodeErr != nil {
		return errors.Join(err, errors.New("local service output unavailable"))
	}
	return err
}
