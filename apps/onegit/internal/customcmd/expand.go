package customcmd

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var (
	// ErrNullByte is returned when an interpolated value contains a NUL byte.
	ErrNullByte = errors.New("interpolated value contains NUL byte")
	// ErrUnsafeNewline is returned when an interpolated value contains CR/LF
	// for a shell (such as Windows cmd.exe) that cannot safely quote newlines.
	ErrUnsafeNewline = errors.New("interpolated value contains newline unsafe for cmd shell")
	// ErrInvalidURL is returned when an expanded URL is malformed or lacks a host.
	ErrInvalidURL = errors.New("invalid URL")
	// ErrUnsupportedURLScheme is returned when an expanded URL uses a scheme
	// other than http or https.
	ErrUnsupportedURLScheme = errors.New("URL scheme must be http or https")
)

// Context provides the Git and user-input values available for placeholder
// interpolation and environment injection.
type Context struct {
	RepoPath      string
	WorktreePath  string
	Branch        string
	SHA           string
	ShortSHA      string
	ParentSHA     string
	RefName       string
	RemoteName    string
	FilePath      string
	SelectedFiles []string
	UserInputs    map[string]string
}

func (c Context) repoPath() string {
	if c.RepoPath != "" {
		return c.RepoPath
	}
	return c.WorktreePath
}

func (c Context) worktreePath() string {
	if c.WorktreePath != "" {
		return c.WorktreePath
	}
	return c.RepoPath
}

func (c Context) shortSHA() string {
	if c.ShortSHA != "" {
		return c.ShortSHA
	}
	if len(c.SHA) > 7 {
		return c.SHA[:7]
	}
	return c.SHA
}

func (c Context) refName() string {
	if c.RefName != "" {
		return c.RefName
	}
	return c.Branch
}

func (c Context) filePath() string {
	if c.FilePath != "" {
		return c.FilePath
	}
	if len(c.SelectedFiles) > 0 {
		return c.SelectedFiles[0]
	}
	return ""
}

func (c Context) selectedFiles() []string {
	if len(c.SelectedFiles) > 0 {
		return c.SelectedFiles
	}
	if c.FilePath != "" {
		return []string{c.FilePath}
	}
	return nil
}

// ApplyDefaults returns a copy of ctx with any missing input keys populated
// from cmd.Inputs defaults.
func ApplyDefaults(cmd Command, ctx Context) Context {
	if len(cmd.Inputs) == 0 {
		return ctx
	}
	inputs := make(map[string]string, len(ctx.UserInputs)+len(cmd.Inputs))
	for k, v := range ctx.UserInputs {
		inputs[k] = v
	}
	for _, field := range cmd.Inputs {
		name := strings.TrimSpace(field.Name)
		if name == "" {
			continue
		}
		if _, exists := inputs[name]; !exists && field.Default != "" {
			inputs[name] = field.Default
		}
	}
	ctx.UserInputs = inputs
	return ctx
}

// ExpandCommand applies default input values from cmd and expands cmd.Script
// using ExpandURL for URL actions or ExpandForShell for shell actions.
func ExpandCommand(cmd Command, ctx Context, shell ShellType) (string, error) {
	ctx = ApplyDefaults(cmd, ctx)
	switch cmd.Action {
	case ActionURL:
		return ExpandURL(cmd.Script, ctx)
	case ActionShell:
		return ExpandForShell(cmd.Script, ctx, ResolveShell(shell))
	default:
		return "", fmt.Errorf("%w: %q", ErrUnsupportedAction, cmd.Action)
	}
}

// Expand performs single-pass placeholder expansion without shell quoting or
// URL encoding. Recognized placeholders use either Onegit brace syntax
// (${repo}, ${worktree}, ${branch}, ${sha}, ${short_sha}, ${parent_sha},
// ${ref}, ${remote}, ${file}, ${files}, ${input:<name>}) or Fork-style syntax
// ($repo, $sha, $branch, $path, $filepath, $ref, $remote, $parentsha, or
// $<inputName>). Unrecognized variables such as $PATH or $HOME are preserved.
func Expand(template string, ctx Context) (string, error) {
	return expandWith(template, ctx, func(ph placeholder, _ quoteState, _ urlPart) (string, error) {
		if ph.isList {
			for _, item := range ph.list {
				if strings.ContainsRune(item, 0) {
					return "", ErrNullByte
				}
			}
			return strings.Join(ph.list, " "), nil
		}
		if strings.ContainsRune(ph.value, 0) {
			return "", ErrNullByte
		}
		return ph.value, nil
	})
}

// ExpandForShell expands placeholders in template with quote-aware escaping
// appropriate for shell so interpolated values cannot break out of quotes or
// inject additional shell commands.
func ExpandForShell(template string, ctx Context, shell ShellType) (string, error) {
	shell = ResolveShell(shell)
	return expandWith(template, ctx, func(ph placeholder, q quoteState, _ urlPart) (string, error) {
		if ph.isList {
			if len(ph.list) == 0 {
				return "", nil
			}
			parts := make([]string, len(ph.list))
			for i, item := range ph.list {
				escaped, err := escapeShellValue(item, shell, q)
				if err != nil {
					return "", err
				}
				parts[i] = escaped
			}
			return strings.Join(parts, " "), nil
		}
		return escapeShellValue(ph.value, shell, q)
	})
}

// ExpandURL expands placeholders in a URL template with context-aware URL
// encoding (path segments vs query parameters vs fragments) and validates that
// the resulting URL has an http:// or https:// scheme and a non-empty host.
func ExpandURL(template string, ctx Context) (string, error) {
	expanded, err := expandWith(template, ctx, func(ph placeholder, _ quoteState, part urlPart) (string, error) {
		val := ph.value
		if ph.isList {
			val = strings.Join(ph.list, ",")
		}
		if strings.ContainsRune(val, 0) {
			return "", ErrNullByte
		}
		return encodeURLValue(val, ph.preservePathSlash, part), nil
	})
	if err != nil {
		return "", err
	}
	expanded = strings.TrimSpace(expanded)
	if err := ValidateURL(expanded); err != nil {
		return "", err
	}
	return expanded, nil
}

// ValidateURL ensures rawURL is a well-formed http:// or https:// URL with a
// non-empty host and no control characters.
func ValidateURL(rawURL string) error {
	if rawURL == "" {
		return fmt.Errorf("%w: empty URL", ErrInvalidURL)
	}
	for _, r := range rawURL {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: contains control character", ErrInvalidURL)
		}
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: got %q", ErrUnsupportedURLScheme, u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("%w: missing host", ErrInvalidURL)
	}
	return nil
}

type placeholder struct {
	name              string
	value             string
	list              []string
	isList            bool
	preservePathSlash bool
}

type quoteState uint8

const (
	quoteNone quoteState = iota
	quoteDouble
	quoteSingle
)

type urlPart uint8

const (
	urlPartAuthorityOrPath urlPart = iota
	urlPartQuery
	urlPartFragment
)

type formatFunc func(ph placeholder, q quoteState, part urlPart) (string, error)

func expandWith(template string, ctx Context, format formatFunc) (string, error) {
	var b strings.Builder
	b.Grow(len(template))

	q := quoteNone
	part := urlPartAuthorityOrPath

	for i := 0; i < len(template); {
		ch := template[i]

		// Track simple quote state for shell-aware escaping. Only handle
		// backslash-escaped quotes so Windows paths like C:\dir\${file} still
		// expand placeholders after a backslash.
		if ch == '\\' && q != quoteSingle && i+1 < len(template) && (template[i+1] == '"' || template[i+1] == '\'' || template[i+1] == '\\') {
			b.WriteByte(ch)
			b.WriteByte(template[i+1])
			i += 2
			continue
		}
		if ch == '\'' && q != quoteDouble {
			if q == quoteSingle {
				q = quoteNone
			} else {
				q = quoteSingle
			}
			b.WriteByte(ch)
			i++
			continue
		}
		if ch == '"' && q != quoteSingle {
			if q == quoteDouble {
				q = quoteNone
			} else {
				q = quoteDouble
			}
			b.WriteByte(ch)
			i++
			continue
		}

		// Track URL component position from literal template characters.
		if ch == '?' && part == urlPartAuthorityOrPath {
			part = urlPartQuery
		} else if ch == '#' {
			part = urlPartFragment
		}

		if ch != '$' {
			b.WriteByte(ch)
			i++
			continue
		}

		// Brace placeholder: ${...}
		if i+1 < len(template) && template[i+1] == '{' {
			end := strings.IndexByte(template[i+2:], '}')
			if end >= 0 {
				key := template[i+2 : i+2+end]
				if ph, ok := resolveBracePlaceholder(key, ctx); ok {
					formatted, err := format(ph, q, part)
					if err != nil {
						return "", err
					}
					b.WriteString(formatted)
					i += end + 3
					continue
				}
			}
			b.WriteByte(ch)
			i++
			continue
		}

		// Fork-style unbraced placeholder: $name
		if i+1 < len(template) && isIdentStart(template[i+1]) {
			j := i + 2
			for j < len(template) && isIdentPart(template[j]) {
				j++
			}
			key := template[i+1 : j]
			if ph, ok := resolveDollarPlaceholder(key, ctx); ok {
				formatted, err := format(ph, q, part)
				if err != nil {
					return "", err
				}
				b.WriteString(formatted)
				i = j
				continue
			}
		}

		b.WriteByte(ch)
		i++
	}
	return b.String(), nil
}

func resolveBracePlaceholder(key string, ctx Context) (placeholder, bool) {
	if strings.HasPrefix(key, "input:") {
		name := strings.TrimPrefix(key, "input:")
		if name == "" {
			return placeholder{}, false
		}
		return placeholder{name: key, value: ctx.UserInputs[name]}, true
	}
	if ph, ok := resolveBuiltinPlaceholder(key, ctx); ok {
		return ph, true
	}
	if val, exists := ctx.UserInputs[key]; exists {
		return placeholder{name: key, value: val}, true
	}
	return placeholder{}, false
}

func resolveDollarPlaceholder(key string, ctx Context) (placeholder, bool) {
	if ph, ok := resolveBuiltinPlaceholder(key, ctx); ok {
		return ph, true
	}
	if val, exists := ctx.UserInputs[key]; exists {
		return placeholder{name: key, value: val}, true
	}
	return placeholder{}, false
}

func resolveBuiltinPlaceholder(key string, ctx Context) (placeholder, bool) {
	// Match lowercase names strictly so uppercase shell environment variables
	// such as $PATH, $HOME or $USER are never clobbered.
	switch key {
	case "repo":
		return placeholder{name: key, value: ctx.repoPath(), preservePathSlash: true}, true
	case "worktree":
		return placeholder{name: key, value: ctx.worktreePath(), preservePathSlash: true}, true
	case "branch":
		return placeholder{name: key, value: ctx.Branch, preservePathSlash: true}, true
	case "sha":
		return placeholder{name: key, value: ctx.SHA}, true
	case "short_sha", "shortsha":
		return placeholder{name: key, value: ctx.shortSHA()}, true
	case "parent_sha", "parentsha":
		return placeholder{name: key, value: ctx.ParentSHA}, true
	case "ref", "refname":
		return placeholder{name: key, value: ctx.refName(), preservePathSlash: true}, true
	case "remote", "remotename":
		return placeholder{name: key, value: ctx.RemoteName}, true
	case "file", "filepath":
		return placeholder{name: key, value: ctx.filePath(), preservePathSlash: true}, true
	case "path":
		// In Fork, $path resolves to the selected file path for file commands,
		// or the worktree/repository path otherwise.
		val := ctx.filePath()
		if val == "" {
			val = ctx.worktreePath()
		}
		return placeholder{name: key, value: val, preservePathSlash: true}, true
	case "files":
		return placeholder{name: key, list: ctx.selectedFiles(), isList: true, preservePathSlash: true}, true
	default:
		return placeholder{}, false
	}
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func escapeShellValue(val string, shell ShellType, q quoteState) (string, error) {
	if strings.ContainsRune(val, 0) {
		return "", ErrNullByte
	}
	if shell == ShellCmd && strings.ContainsAny(val, "\r\n") {
		return "", ErrUnsafeNewline
	}
	if val == "" {
		if q != quoteNone {
			return "", nil
		}
		switch shell {
		case ShellCmd:
			return `""`, nil
		default:
			return `''`, nil
		}
	}
	if isSafeBareToken(val) {
		return val, nil
	}

	switch shell {
	case ShellCmd:
		return escapeCmdValue(val, q), nil
	case ShellPowerShell, ShellPWSH:
		return escapePowerShellValue(val, q), nil
	default:
		return escapePOSIXValue(val, q), nil
	}
}

// isSafeBareToken reports whether s contains only characters that need no
// quoting in POSIX sh, PowerShell or Windows cmd.exe.
func isSafeBareToken(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '-' || c == '/' || c == '@' || c == ':' || c == '+'
		if !ok {
			return false
		}
	}
	return len(s) > 0
}

func escapePOSIXValue(val string, q quoteState) string {
	switch q {
	case quoteSingle:
		return strings.ReplaceAll(val, `'`, `'\''`)
	case quoteDouble:
		var b strings.Builder
		b.Grow(len(val) + 4)
		for i := 0; i < len(val); i++ {
			switch val[i] {
			case '\\', '"', '$', '`':
				b.WriteByte('\\')
			}
			b.WriteByte(val[i])
		}
		return b.String()
	default:
		return `'` + strings.ReplaceAll(val, `'`, `'\''`) + `'`
	}
}

func escapePowerShellValue(val string, q quoteState) string {
	switch q {
	case quoteSingle:
		return strings.ReplaceAll(val, `'`, `''`)
	case quoteDouble:
		var b strings.Builder
		b.Grow(len(val) + 4)
		for i := 0; i < len(val); i++ {
			switch val[i] {
			case '`', '"', '$':
				b.WriteByte('`')
			}
			b.WriteByte(val[i])
		}
		return b.String()
	default:
		return `'` + strings.ReplaceAll(val, `'`, `''`) + `'`
	}
}

func escapeCmdValue(val string, q quoteState) string {
	// Double internal quotes so values cannot terminate an enclosing quoted
	// string and inject cmd metacharacters such as & or |.
	escaped := strings.ReplaceAll(val, `"`, `""`)
	if q == quoteDouble {
		return escaped
	}
	return `"` + escaped + `"`
}

func encodeURLValue(val string, preservePathSlash bool, part urlPart) string {
	switch part {
	case urlPartQuery:
		return url.QueryEscape(val)
	case urlPartFragment:
		return url.PathEscape(val)
	default:
		if preservePathSlash {
			// Normalize Windows path separators and encode each segment so
			// nested branch names (feature/foo) and file paths (a/b/c.go) keep
			// their slash separators while special characters are escaped.
			normalized := strings.ReplaceAll(val, `\`, `/`)
			segments := strings.Split(normalized, `/`)
			for i, seg := range segments {
				segments[i] = url.PathEscape(seg)
			}
			return strings.Join(segments, `/`)
		}
		return url.PathEscape(val)
	}
}
