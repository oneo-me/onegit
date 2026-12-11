package gitview

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// rebaseRoot is the sentinel base meaning `git rebase -i --root`, including
// the repository's root commit in the interactive rebase list.
const rebaseRoot = "--root"

// RebaseAction is what an interactive rebase does with a commit.
type RebaseAction int

const (
	RebasePick RebaseAction = iota
	RebaseReword
	RebaseEdit
	RebaseSquash
	RebaseFixup
	RebaseDrop
)

// RebaseCommit is one commit of an interactive rebase and what to do with
// it. Message replaces a reworded or squashed commit's message.
type RebaseCommit struct {
	Commit  Commit
	Action  RebaseAction
	Message string
}

// RebaseCommits lists the commits from base to HEAD, oldest first, that an
// interactive rebase would edit. Pass rebaseRoot to include the root commit.
func (g Git) RebaseCommits(path, base string) ([]Commit, error) {
	revRange := base + "..HEAD"
	if base == rebaseRoot {
		revRange = "HEAD"
	}
	out, err := g.output(historyTimeout, path, "--no-optional-locks", "log", "--reverse", "-z",
		"--pretty=format:"+commitFormat, revRange)
	if err != nil {
		return nil, err
	}
	return parseCommits(string(out)), nil
}

// InteractiveRebase replays commits oldest first as their actions say,
// starting from base (or --root when base == rebaseRoot).
func (g Git) InteractiveRebase(path, base string, commits []RebaseCommit, autostash bool) error {
	if len(commits) == 0 {
		return errors.New("no commits to rebase")
	}
	var todo strings.Builder
	// editorMsgs maps each sequential GIT_EDITOR invocation (1-based) to an
	// optional replacement message; empty string leaves Git's default message.
	var editorMsgs []string
	for i := 0; i < len(commits); i++ {
		rc := commits[i]
		action := "pick"
		switch rc.Action {
		case RebaseReword:
			action = "reword"
			msg := rc.Message
			if strings.TrimSpace(msg) == "" {
				msg = fullMessage(rc.Commit)
			}
			editorMsgs = append(editorMsgs, strings.TrimRight(msg, "\n"))
		case RebaseEdit:
			action = "edit"
		case RebaseSquash:
			if i == 0 {
				return errors.New("the first commit cannot be squashed")
			}
			action = "squash"
		case RebaseFixup:
			if i == 0 {
				return errors.New("the first commit cannot be fixed up")
			}
			action = "fixup"
		case RebaseDrop:
			action = "drop"
		}
		todo.WriteString(action + " " + rc.Commit.Hash + " " + strings.ReplaceAll(rc.Commit.Subject, "\n", " ") + "\n")

		// When a chain of squash/fixup rows ends and contains at least one
		// squash, Git opens GIT_EDITOR once for the combined message.
		if rc.Action == RebaseSquash || rc.Action == RebaseFixup {
			isEnd := i+1 >= len(commits) || (commits[i+1].Action != RebaseSquash && commits[i+1].Action != RebaseFixup)
			if isEnd {
				hasSquash := false
				customMsg := ""
				for j := i; j >= 0 && (commits[j].Action == RebaseSquash || commits[j].Action == RebaseFixup); j-- {
					if commits[j].Action == RebaseSquash {
						hasSquash = true
						if customMsg == "" {
							trimmed := strings.TrimSpace(commits[j].Message)
							if trimmed != "" && trimmed != strings.TrimSpace(fullMessage(commits[j].Commit)) {
								customMsg = strings.TrimRight(commits[j].Message, "\n")
							}
						}
					}
				}
				if hasSquash {
					editorMsgs = append(editorMsgs, customMsg)
				}
			}
		}
	}
	dir, err := os.MkdirTemp("", "onegit-rebase-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	todoPath := filepath.Join(dir, "todo")
	if err := os.WriteFile(todoPath, []byte(todo.String()), 0o600); err != nil {
		return err
	}
	sequence := filepath.Join(dir, "sequence.sh")
	sequenceBody := "#!/bin/sh\ncat " + shellQuote(filepath.ToSlash(todoPath)) + " > \"$1\"\n"
	if err := os.WriteFile(sequence, []byte(sequenceBody), 0o700); err != nil {
		return err
	}
	stepFile := filepath.Join(dir, "step")
	editor := filepath.Join(dir, "editor.sh")
	var script strings.Builder
	script.WriteString("#!/bin/sh\n")
	script.WriteString("n=$(cat " + shellQuote(filepath.ToSlash(stepFile)) + " 2>/dev/null || echo 0)\n")
	script.WriteString("n=$((n + 1))\n")
	script.WriteString("echo \"$n\" > " + shellQuote(filepath.ToSlash(stepFile)) + "\n")
	script.WriteString("case \"$n\" in\n")
	for idx, msg := range editorMsgs {
		if msg == "" {
			continue
		}
		msgFile := filepath.Join(dir, fmt.Sprintf("msg-%d.txt", idx+1))
		if err := os.WriteFile(msgFile, []byte(msg+"\n"), 0o600); err != nil {
			return err
		}
		script.WriteString(fmt.Sprintf("%d)\ncat %s > \"$1\"\n;;\n", idx+1, shellQuote(filepath.ToSlash(msgFile))))
	}
	script.WriteString("esac\n")
	if err := os.WriteFile(editor, []byte(script.String()), 0o700); err != nil {
		return err
	}
	env := []string{
		"GIT_SEQUENCE_EDITOR=sh " + shellQuote(filepath.ToSlash(sequence)),
		"GIT_EDITOR=sh " + shellQuote(filepath.ToSlash(editor)),
	}
	args := []string{"rebase", "--interactive", "--no-autostash"}
	if autostash {
		args[2] = "--autostash"
	}
	if base == rebaseRoot {
		args = append(args, "--root")
	} else {
		args = append(args, base)
	}
	_, err = g.withEnv(env...).runFor(networkTimeout, path, args...)
	return err
}

// fullMessage is a commit's subject and body, with the body when it has one.
func fullMessage(c Commit) string {
	if c.Body == "" {
		return c.Subject
	}
	return c.Subject + "\n\n" + c.Body
}

// shellQuote quotes s for a POSIX shell, including as a case pattern.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
