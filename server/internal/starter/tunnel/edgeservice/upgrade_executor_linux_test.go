//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
)

func TestV2PublicationRejectsReplacedNamedDirectory(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "owned")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = os.Rename(path, path+"-old"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	err = publishLayout(context.Background(), r, "deployment.json", testSlot, []byte("private-layout"), nil, 0600, uint32(os.Getuid()), uint32(os.Getgid()))
	if err == nil {
		t.Fatal("publication accepted an FD whose named namespace changed")
	}
	for _, p := range []string{path, path + "-old"} {
		entries, err := os.ReadDir(p)
		if err != nil || len(entries) != 0 {
			t.Fatal("replaced namespace mutated")
		}
	}
}

func TestV2OwnedPublicationCASNoReplaceContextAndOriginalCause(t *testing.T) {
	r, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	uid, gid := uint32(os.Getuid()), uint32(os.Getgid())
	ctx := context.Background()
	first, second := []byte(`{"version":1}`), []byte(`{"version":2}`)
	if err = publishLayout(ctx, r, "deployment.json", testSlot, first, nil, 0600, uid, gid); err != nil {
		t.Fatal(err)
	}
	if err = publishLayout(ctx, r, "deployment.json", testSlot, second, nil, 0600, uid, gid); err == nil {
		t.Fatal("new publication overwrote existing record")
	}
	if err = publishLayout(ctx, r, "deployment.json", testSlot, second, []byte("stale"), 0600, uid, gid); !errors.Is(err, errJournalVersion) {
		t.Fatal("stale local version accepted")
	}
	if err = publishLayout(ctx, r, "deployment.json", testSlot, second, first, 0600, uid, gid); err != nil {
		t.Fatal(err)
	}
	raw, err := strictFile(r, "deployment.json", 8192, 0600, uid, gid)
	if err != nil || !bytes.Equal(raw, second) {
		t.Fatal("atomic readback drift")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err = publishLayout(cancelled, r, unitName(testInstance), testSlot, first, nil, 0644, uid, gid); !errors.Is(err, context.Canceled) {
		t.Fatal("original cancellation lost")
	}
	entries, err := os.ReadDir(r.Name())
	if err != nil || len(entries) != 1 || entries[0].Name() != "deployment.json" {
		t.Fatal("private publication temporary leaked")
	}
	if _, err = strictFile(r, "deployment.json", 8192, 0644, uid, gid); err == nil {
		t.Fatal("wrong private mode accepted")
	}
	if _, err = strictFile(r, "deployment.json", 8192, 0600, uid+1, gid); err == nil {
		t.Fatal("foreign owner projection accepted")
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if err = publishLayout(ctx, r, "deployment.json", testSlot, first, nil, 0600, uid, gid); !errors.Is(err, os.ErrClosed) {
		t.Fatal("original fd error lost")
	}
}

func TestV2PublicationPreservesForeignSymlinkAndHardlink(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "unknown name", "invalid operation"} {
		t.Run(kind, func(t *testing.T) {
			path := t.TempDir()
			r, err := os.OpenRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			foreign := filepath.Join(path, "foreign")
			before := []byte("foreign-retained")
			if err = os.WriteFile(foreign, before, 0600); err != nil {
				t.Fatal(err)
			}
			name, operation := "deployment.json", testSlot
			var expected []byte
			switch kind {
			case "symlink":
				err = os.Symlink(foreign, filepath.Join(path, name))
			case "hardlink":
				err = os.Link(foreign, filepath.Join(path, name))
				expected = before
			case "unknown name":
				name = "../foreign"
			case "invalid operation":
				operation = "../private-marker"
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = publishLayout(context.Background(), r, name, operation, []byte("new"), expected, 0600, uint32(os.Getuid()), uint32(os.Getgid())); err == nil {
				t.Fatal("foreign publication accepted")
			}
			after, err := os.ReadFile(foreign)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("foreign bytes changed")
			}
		})
	}
}

func systemdFixture(slot string, v2 bool) []byte {
	config := slotDir(testInstance, slot) + "/edge.json"
	if v2 {
		config = securityDir(testInstance) + "/edge.json"
	}
	binary := slotDir(testInstance, slot) + "/starteredge"
	return []byte("LoadState=loaded\nActiveState=inactive\nSubState=dead\nMainPID=0\nUser=" + userName(testInstance) + "\nGroup=" + userName(testInstance) + "\nExecStart={ path=" + binary + " ; argv[]=" + binary + " run -config " + config + " ; ignore_errors=no ; start_time=[n/a] ; stop_time=[n/a] ; pid=0 ; code=(null) ; status=0/0 }\nFragmentPath=" + unitFile(testInstance) + "\nNeedDaemonReload=no\nDropInPaths=\n")
}
func TestV2ActualShowParserRequiresLoadedUnitAccountAndFixedSecurityPath(t *testing.T) {
	for _, v2 := range []bool{false, true} {
		raw := systemdFixture(testSlot, v2)
		s, err := parseSystemdFacts(raw, testInstance)
		if err != nil || !s.inactive() || s.ReloadPending || !s.execMatches(testInstance, testSlot, v2) || s.execMatches(testInstance, testSlot, !v2) {
			t.Fatal("known loaded unit not exact")
		}
	}
	base := string(systemdFixture(testSlot, true))
	for _, bad := range []string{base + "MainPID=0\n", strings.Replace(base, "User="+userName(testInstance), "User=root", 1), strings.Replace(base, "MainPID=0", "MainPID=-1", 1), strings.Replace(base, "LoadState=loaded", "LoadState=not-found", 1), strings.Replace(base, "FragmentPath="+unitFile(testInstance), "FragmentPath=/foreign.service", 1), strings.Replace(base, "DropInPaths=", "DropInPaths=/foreign/override.conf", 1), strings.Repeat("x", 8193)} {
		if _, err := parseSystemdFacts([]byte(bad), testInstance); err == nil {
			t.Fatal("unknown loaded state accepted")
		}
	}
	s, err := parseSystemdFacts([]byte(strings.Replace(base, " run -config ", " run --foreign ", 1)), testInstance)
	if err == nil && s.execMatches(testInstance, testSlot, true) {
		t.Fatal("different loaded command accepted")
	}
	s, err = parseSystemdFacts([]byte(strings.Replace(base, "NeedDaemonReload=no", "NeedDaemonReload=yes", 1)), testInstance)
	if err != nil || !s.ReloadPending {
		t.Fatal("pending reload erased")
	}
}

func TestV2PIDBirthDoesNotUsePIDAloneAndInvalidCLIInputsTouchNoHost(t *testing.T) {
	raw := func(start string) []byte {
		return []byte("42 (starteredge name) S " + strings.Repeat("0 ", 18) + start + " 0 0")
	}
	first, err := procBirthBytes(raw("10"), 42)
	if err != nil {
		t.Fatal("known kernel projection invalid")
	}
	second, err := procBirthBytes(raw("11"), 42)
	if err != nil || first == second {
		t.Fatal("PID reuse crossed old-process fence")
	}
	for _, bad := range [][]byte{raw("0"), raw("bad"), []byte("42 malformed"), bytes.Repeat([]byte("x"), 4097)} {
		if _, err := procBirthBytes(bad, 42); err == nil {
			t.Fatal("unknown process projection accepted")
		}
	}
	if _, err := procBirthBytes(raw("10"), 43); err == nil {
		t.Fatal("foreign PID accepted")
	}
	for _, verb := range []string{"adopt", "stage", "switch", "rollback", "cancel-stage", "recover", "status", "unknown"} {
		result, err := Upgrade(context.Background(), verb, UpgradeInput{InstanceID: "../private-marker"})
		if err == nil || result.InstanceID != "" || strings.Contains(result.Code, "private-marker") {
			t.Fatal("invalid root request escaped input gate")
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Upgrade(cancelled, "status", UpgradeInput{InstanceID: testInstance}); !errors.Is(err, context.Canceled) {
		t.Fatal("pre-platform cancellation not retained")
	}
	cmd := localCommand(context.Background(), "/usr/bin/systemctl", "show", "--no-pager", "--", unitName(testInstance))
	if strings.Join(cmd.Env, "|") != "PATH=/usr/sbin:/usr/bin:/sbin:/bin|LC_ALL=C" || cmd.Args[0] != "/usr/bin/systemctl" || cmd.Args[len(cmd.Args)-1] != unitName(testInstance) {
		t.Fatal("root command retained caller environment")
	}
}

func TestV2SwitchValuePreservesCurrentSecurityAndCredentialOnRollback(t *testing.T) {
	j := upgradeFixture("upgrade")
	j.Phase = "old-stopped"
	d := deploymentV2{Format: "starter-edge-deployment/v2", InstanceID: j.InstanceID, Version: j.ExpectedDeploymentVersion, CurrentSlot: j.CurrentSlot, UID: j.ServiceUID, GID: j.ServiceGID, SecurityVersion: j.SecurityVersion, ConfigSHA: j.ConfigSHA, CAHash: j.CAHash, SecurityDigest: j.SecurityDigest, CredentialName: "credential-current.json"}
	b, err := switchedDeployment(d, j)
	if err != nil {
		t.Fatal("known A to B plan invalid")
	}
	back := upgradeFixture("rollback")
	back.Phase = "old-stopped"
	back.ExpectedDeploymentVersion = b.Version
	back.TargetDeploymentVersion = b.Version + 1
	back.CurrentSlot = b.CurrentSlot
	back.CandidateSlot = b.PreviousSlot
	back.CurrentSHA, back.CandidateSHA = j.CandidateSHA, j.CurrentSHA
	a, err := switchedDeployment(b, back)
	if err != nil || a.CurrentSlot != d.CurrentSlot || a.PreviousSlot != b.CurrentSlot || a.Version != d.Version+2 {
		t.Fatal("known B to A plan invalid")
	}
	for _, x := range []deploymentV2{b, a} {
		if x.ConfigSHA != d.ConfigSHA || x.CAHash != d.CAHash || x.SecurityDigest != d.SecurityDigest || x.SecurityVersion != d.SecurityVersion || x.CredentialName != d.CredentialName || x.UID != d.UID || x.GID != d.GID {
			t.Fatal("binary switch restored old security material")
		}
	}
	bad := back
	bad.ConfigSHA = strings.Repeat("f", 64)
	if _, err := switchedDeployment(b, bad); err == nil {
		t.Fatal("stale security approved by journal")
	}
	bad = back
	bad.ExpectedDeploymentVersion++
	if _, err := switchedDeployment(b, bad); err == nil {
		t.Fatal("stale local version accepted")
	}
	raw, _ := json.Marshal(a)
	var decoded deploymentV2
	if strictJSON(raw, &decoded) != nil || decoded != a {
		t.Fatal("v2 closed record roundtrip failed")
	}
	reserved := j
	reserved.Version = math.MaxInt64 - 4
	if journalRoom(reserved, 5) || !journalRoom(reserved, 4) {
		t.Fatal("journal overflow could occur after stopping old current")
	}
}

func TestV2AdoptValuePreservesCAACLControlAndPrivateCredentialReference(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	old := serviceRecord{Format: "starter-edge-service/v1", InstanceID: testInstance, SlotID: testSlot, Version: 2, UID: 1001, GID: 1001}
	cfg := edge.Config{ControlURL: "https://control.invalid", CAFile: slotDir(testInstance, testSlot) + "/control-ca.pem", CredentialFile: stateDir(testInstance) + "/credential-current.json", Rules: []edge.Rule{{CIDR: "192.0.2.8/32", Host: "192.0.2.8", Ports: []int{8080}}}}
	before, _ := json.Marshal(cfg)
	identityBefore, _ := edge.SecurityDigest(cfg, ca)
	d, next, raw, err := adoptedDeployment(old, cfg, ca, "33333333-3333-4333-8333-333333333333")
	if err != nil || !d.valid() || d.PreviousSlot != "" || d.Version != 3 || d.ConfigSHA != sum(raw) || d.ConfigSHA == sum(before) || d.CAHash != sum(ca) || d.SecurityDigest != identityBefore || next.ControlURL != cfg.ControlURL || next.CredentialFile != cfg.CredentialFile || next.CAFile != securityDir(testInstance)+"/control-ca.pem" {
		t.Fatal("adopt changed runtime security instead of only paths")
	}
	after, _ := json.Marshal(cfg)
	if !bytes.Equal(before, after) {
		t.Fatal("adopt mutated caller config")
	}
	bad := cfg
	bad.CredentialFile = "/foreign/credential.json"
	if _, _, _, err := adoptedDeployment(old, bad, ca, d.CurrentSlot); err == nil {
		t.Fatal("adopt moved private credential ownership")
	}
	bad = cfg
	bad.Rules = []edge.Rule{{CIDR: "192.0.2.9/32", Host: "192.0.2.9", Ports: []int{8080}}}
	changed, err := edge.SecurityDigest(bad, ca)
	if err != nil || changed == identityBefore {
		t.Fatal("effective ACL change retained safety digest")
	}
}

func TestV2CandidateBundleClosedContentAndStrictJSON(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"starteredge", "starteredge-artifact.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("nonexecutable-owned-fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := closedCandidateBundle(dir); err != nil {
		t.Fatal("exact bundle names rejected")
	}
	foreign := filepath.Join(dir, "unknown")
	if err := os.WriteFile(foreign, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := closedCandidateBundle(dir); err == nil {
		t.Fatal("extra candidate input accepted")
	}
	if err := os.Remove(foreign); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "starteredge")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "starteredge-artifact.json"), filepath.Join(dir, "starteredge")); err != nil {
		t.Fatal(err)
	}
	if err := closedCandidateBundle(dir); err == nil {
		t.Fatal("candidate symlink accepted")
	}
	var value deploymentV2
	for _, raw := range [][]byte{[]byte(`{"version":1,"version":2}`), []byte(`{"unknown":true}`)} {
		if strictJSON(raw, &value) == nil {
			t.Fatal("ambiguous local record accepted")
		}
	}
}

func TestV2UnacknowledgedStartCanBeExplicitlyConfirmedWithoutReplaying(t *testing.T) {
	j := upgradeFixture("upgrade")
	j.Phase = "reloaded"
	o := upgradeFacts(j, true, "candidate")
	got := decideUpgrade(j, o)
	if got.NextAction != "explicit_confirm_candidate_started" || !got.Running {
		t.Fatal("known new process after lost start result has no legal confirmation", got)
	}
	next := j
	next.Version++
	next.Phase = "candidate-started"
	if err := journalSuccessor(j, next, j.Version); err != nil {
		t.Fatal("explicit confirmation has no legal phase transition")
	}
	bad := o
	bad.OldProcessGone = false
	if decideUpgrade(j, bad).NextAction != "inspect_service_without_replaying" {
		t.Fatal("live old PID mistaken for completed switch")
	}
	bad = o
	bad.RecordSlot = j.CurrentSlot
	if decideUpgrade(j, bad).NextAction != "inspect_service_without_replaying" {
		t.Fatal("mixed deployment guessed after lost result")
	}
}
