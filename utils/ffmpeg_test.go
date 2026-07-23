package utils

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type recordingCommandRunner struct {
	called     bool
	context    context.Context
	executable string
	args       []string
}

func (r *recordingCommandRunner) Run(ctx context.Context, executable string, args []string, _ io.Writer) error {
	r.called = true
	r.context = ctx
	r.executable = executable
	r.args = append([]string(nil), args...)
	return nil
}

func TestMergeUsesInjectedContextExactExecutableAndRunner(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.mp4")
	second := filepath.Join(root, "second.mp4")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("part"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.WithValue(context.Background(), struct{}{}, "invocation")
	runner := &recordingCommandRunner{}
	output := filepath.Join(root, "merged.mp4")
	if err := MergeFilesWithSameExtension(FFmpegOptions{
		Context:    ctx,
		Executable: filepath.Join(root, "verified", "ffmpeg"),
		Runner:     runner,
	}, []string{first, second}, output); err != nil {
		t.Fatal(err)
	}
	if !runner.called || runner.context != ctx || runner.executable != filepath.Join(root, "verified", "ffmpeg") {
		t.Fatalf("runner call = %#v", runner)
	}
	wantArgs := []string{"-y", "-i", first, "-i", second, "-c:v", "copy", "-c:a", "copy", output}
	if !reflect.DeepEqual(runner.args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", runner.args, wantArgs)
	}
	for _, path := range []string{first, second} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("merged part %q was not removed: %v", path, err)
		}
	}
}

func TestMergeRejectsMissingOwnershipAndCancelledContextBeforeRunner(t *testing.T) {
	runner := &recordingCommandRunner{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, options := range []FFmpegOptions{
		{},
		{Context: context.Background(), Executable: "ffmpeg"},
		{Context: context.Background(), Runner: runner},
		{Context: ctx, Executable: "ffmpeg", Runner: runner},
	} {
		if err := MergeFilesWithSameExtension(options, nil, "output.mp4"); err == nil {
			t.Fatalf("MergeFilesWithSameExtension(%#v) error = nil", options)
		}
	}
	if runner.called {
		t.Fatal("runner was called without complete live invocation ownership")
	}
}
