package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

// LaunchACPTerminal opens the user's terminal on a fixed, catalog-provided
// install or sign-in command for an ACP agent. Sasmita never runs the
// command itself and never sees its credentials: the agent binary runs in
// the user's terminal, opens its own browser sign-in, and stores its own
// login. Only commands from the backend catalog (see
// ProviderService.ACPAgentTerminalCommand) can reach this launcher.
func (s *Service) LaunchACPTerminal(ctx context.Context, agentName, action string) error {
	if s.providers == nil {
		return errProvidersUnavailable
	}
	command, err := s.providers.ACPAgentTerminalCommand(agentName, action)
	if err != nil {
		return err
	}
	return launchTerminalCommand(command)
}

func launchTerminalCommand(command string) error {
	switch runtime.GOOS {
	case "darwin":
		suffix, content := acpTerminalScript(command)
		path, err := writeTerminalScript(suffix, content)
		if err != nil {
			return err
		}
		return exec.Command("open", "-a", "Terminal", path).Run()
	case "windows":
		suffix, content := acpTerminalScript(command)
		path, err := writeTerminalScript(suffix, content)
		if err != nil {
			return err
		}
		return exec.Command("cmd", "/c", "start", "", path).Start()
	case "linux":
		suffix, content := acpTerminalScript(command)
		path, err := writeTerminalScript(suffix, content)
		if err != nil {
			return err
		}
		for _, term := range linuxTerminals {
			bin, err := exec.LookPath(term.binary)
			if err != nil {
				continue
			}
			return exec.Command(bin, append(term.args, path)...).Start()
		}
		return fmt.Errorf("no supported terminal emulator found on PATH")
	default:
		return fmt.Errorf("guided terminal is not supported on %s", runtime.GOOS)
	}
}

type linuxTerminal struct {
	binary string
	args   []string
}

var linuxTerminals = []linuxTerminal{
	{"gnome-terminal", []string{"--", "bash"}},
	{"konsole", []string{"-e", "bash"}},
	{"xfce4-terminal", []string{"-x", "bash"}},
	{"alacritty", []string{"-e", "bash"}},
	{"kitty", []string{"bash"}},
	{"xterm", []string{"-e", "bash"}},
	{"foot", []string{"bash"}},
}

// acpTerminalScript renders the fixed command into the platform's script
// form. The trailing prompt keeps the window open so non-TTY output (and
// browser sign-in instructions) stays readable after the command exits.
func acpTerminalScript(command string) (suffix, content string) {
	switch runtime.GOOS {
	case "windows":
		return ".bat", "@echo off\r\n" + command + "\r\necho.\r\necho Sasmita: finished. Close this window and return to Sasmita.\r\npause\r\n"
	case "linux":
		return ".sh", "#!/bin/bash\n" + command + "\n\nprintf '\\nSasmita: finished. Close this window and return to Sasmita.\\n'\nread -r _\n"
	default:
		return ".command", "#!/bin/zsh\n" + command + "\n\nprintf '\\nSasmita: finished. Close this window and return to Sasmita.\\n'\nread -r _\n"
	}
}

func writeTerminalScript(suffix, content string) (string, error) {
	f, err := os.CreateTemp("", "sasmita-acp-*"+suffix)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		return "", err
	}
	_ = f.Chmod(0o755)
	return f.Name(), nil
}
