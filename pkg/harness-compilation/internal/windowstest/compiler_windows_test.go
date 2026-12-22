package windowstest

import (
	"testing"
	"testing/fstest"

	hcc "github.com/Adyen/agent-marketplace/pkg/harness-compilation"
)

const skillDoc = "---\nname: review\ndescription: Review the diff\nx-agent-marketplace-kind: command\ntriggers:\n  - user\nallowed-tools:\n  - read\n---\nInert command body.\n"
const skillPath = "skills/review/SKILL.md"

func compileFixture(t *testing.T) *hcc.Result {
	t.Helper()
	src := fstest.MapFS{".devin/" + skillPath: {Data: []byte(skillDoc)}}
	result, err := hcc.Convert(src, hcc.HarnessDevin, hcc.TargetDevin)
	if err != nil {
		t.Fatal(err)
	}
	if result.HasErrors() || len(result.Artifacts) != 1 {
		t.Fatalf("conversion did not yield one artifact: %+v", result)
	}
	artifact := result.Artifacts[0]
	if artifact.Path != skillPath || string(artifact.Bytes) != skillDoc {
		t.Fatalf("artifact = %q, %q; want %q, %q", artifact.Path, artifact.Bytes, skillPath, skillDoc)
	}
	return result
}

// spec: harness-compilation/windows-in-memory-conversion-preserves-expected-artifacts
func TestWindowsCompilerRoundTripsConvertedSkill(t *testing.T) {
	compileFixture(t)
}
