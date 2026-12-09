package utils

import (
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
)

// RunShell runs command with the shell of the platform (sh -c, cmd /C on
// Windows) in dir as a child process. Its output is streamed as it is written
// to stdout and stderr, it reads the terminal's input, and it gets this
// process's environment.
func RunShell(dir, command string, stdout, stderr io.Writer) error {
	return RunShellEnv(context.Background(), dir, command, nil, os.Stdin, stdout, stderr)
}

// RunShellEnv is RunShell with extra variables ("NAME=value") on top of the
// environment of this process, the input to read (nil reads none) and a
// context that kills the command when it is done.
func RunShellEnv(ctx context.Context, dir, command string, env []string, stdin io.Reader, stdout, stderr io.Writer) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}
