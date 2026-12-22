// Package skill is the skill that tells an agent bijou is there. It says
// little, and leaves the rest to bijou help and -h. bijou installs it for
// the agents on this computer, and the app's own AI chat has it built in.
package skill

import _ "embed"

//go:embed SKILL.md
var MD string
