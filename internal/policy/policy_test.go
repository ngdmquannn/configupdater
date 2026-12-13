package policy

import (
	"testing"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/appconfig"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

// arenaDev is the policy of examples/sharded-server/configupdater.yaml.
var arenaDev = v1alpha1.Policy{
	AllowFlags:       []string{"ARENA_*"},
	DenyFlags:        []string{"ARENA_SHARD_ID", "*_KEY", "*_SECRET", "*_URL"},
	AllowPassthrough: []string{"ARENA_PAYMENT_KEY", "ARENA_SHARD_ID"},
}

func keys(vs []validate.Violation) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		if v.Rule != validate.RulePolicy {
			panic("unexpected rule " + v.Rule)
		}
		out[i] = v.Key
	}
	return out
}

func check(t *testing.T, p v1alpha1.Policy, w appconfig.WorkloadConfig, envMode bool, want ...string) {
	t.Helper()
	got := keys(Check(p, "server", w, envMode))
	if len(got) != len(want) {
		t.Fatalf("violations for %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("violations for %v, want %v", got, want)
		}
	}
}

func TestDenyWinsOverAllow(t *testing.T) {
	check(t, arenaDev, appconfig.WorkloadConfig{Flags: map[string]string{
		"ARENA_ENV": "dev", "ARENA_SHARD_ID": "1", "ARENA_API_KEY": "x", "OTHER": "1",
	}}, false, "ARENA_API_KEY", "ARENA_SHARD_ID", "OTHER")
}

func TestPassthroughUsesItsOwnList(t *testing.T) {
	check(t, arenaDev, appconfig.WorkloadConfig{Passthrough: []string{"ARENA_SHARD_ID", "ARENA_PAYMENT_KEY", "DATABASE_URL"}},
		false, "DATABASE_URL")
	check(t, v1alpha1.Policy{AllowFlags: []string{"*"}}, appconfig.WorkloadConfig{Passthrough: []string{"X"}}, false, "X")
}

func TestNoAllowListBlocksEverything(t *testing.T) {
	check(t, v1alpha1.Policy{}, appconfig.WorkloadConfig{
		Flags: map[string]string{"a": "1"}, Env: map[string]string{"B": "1"},
	}, false, "B", "a")
}

func TestEnvGlobsIgnoreCase(t *testing.T) {
	p := v1alpha1.Policy{AllowEnv: []string{"feature_*"}, DenyEnv: []string{"FEATURE_SECRET*"}}
	check(t, p, appconfig.WorkloadConfig{Env: map[string]string{"FEATURE_X": "1", "Feature_Secret_Y": "1"}},
		false, "Feature_Secret_Y")
}

func TestEnvModeChecksFlagsAgainstEnvLists(t *testing.T) {
	p := v1alpha1.Policy{AllowFlags: []string{"*"}, AllowEnv: []string{"FEATURE_*"}}
	check(t, p, appconfig.WorkloadConfig{Flags: map[string]string{"FEATURE_X": "1", "debug": "1"}}, true, "debug")
	check(t, p, appconfig.WorkloadConfig{Flags: map[string]string{"FEATURE_X": "1", "debug": "1"}}, false)
}

func TestDenyIgnoresCaseAndSeparators(t *testing.T) {
	p := v1alpha1.Policy{AllowFlags: []string{"*"}, DenyFlags: []string{"ARENA_SHARD_ID", "admin-*"}}
	check(t, p, appconfig.WorkloadConfig{Flags: map[string]string{
		"ARENA_SHARD_Id": "1", "arena-shard-id": "1", "ADMIN_API": "1", "debug": "1",
	}}, false, "ADMIN_API", "ARENA_SHARD_Id", "arena-shard-id")
}
