package shellsession

import (
	"fmt"
	"io"
)

// escapeHelp is one literal, so mutation testing has no compile-time concatenation to change.
const escapeHelp = "\r\nSupported escape sequence commands:\r\n  ~? - this help message\r\n  ~~ - send the ~ character to the remote target\r\n  ~- - disable escape sequences for the rest of this session\r\n  ~. - disconnect and terminate session\r\n(Note that escapes are only recognized immediately after newline.)\r\n"

const escapeDisabled = "\r\nEscape sequences disabled for this session.\r\n"

// escapeFilter recognises SSH-style escape sequences: a newline, then ~, then a command character.
type escapeFilter struct {
	disabled bool
	newline  bool // the last byte was a newline
	escaped  bool // a ~ followed that newline and is held back until the next byte
}

// filter returns the bytes of in to send to the agent, and whether ~. asked to terminate the session.
// Messages for the user are written to out.
func (f *escapeFilter) filter(in []byte, out io.Writer) ([]byte, bool, error) {
	// One more than in, because a ~ held back from the previous call can be sent with this one.
	toSend := make([]byte, 0, len(in)+1)

	for _, b := range in {
		switch {
		case f.disabled:
			toSend = append(toSend, b)
		case f.escaped:
			f.escaped, f.newline = false, false

			switch b {
			case '.':
				return nil, true, nil
			case '?':
				if _, err := fmt.Fprint(out, escapeHelp); err != nil {
					return nil, false, fmt.Errorf("writing escape sequence help: %w", err)
				}
			case '-':
				f.disabled = true

				if _, err := fmt.Fprint(out, escapeDisabled); err != nil {
					return nil, false, fmt.Errorf("writing escape sequence message: %w", err)
				}
			case '~':
				toSend = append(toSend, '~')
			default:
				// Not a command, so send the held ~ and this byte.
				toSend = append(toSend, '~', b)
			}
		case f.newline && b == '~':
			f.escaped = true
		default:
			f.newline = b == '\n' || b == '\r'
			toSend = append(toSend, b)
		}
	}

	return toSend, false, nil
}
