package xbuddy

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// argToolMapping is the argument of START_PRINT that tells a multi-tool
// printer which of its tools prints each tool of the file, so the printer
// starts without asking at its screen.
//
// The host forwards it as an opaque value and gives it no meaning. Its form is
// the firmware's, and it reaches the printer as it was written: an object
// whose key is the file's tool and whose value lists the printer's tools that
// print it, the first one first and each further one taking over when the one
// before it runs out of filament. Tools count from 1 on both sides, as the
// firmware and the printer's screen count them, unlike the tool indexes the
// rest of the API counts from 0. So {"1":[2,5]} prints the file's first tool,
// its T0, with the printer's second tool and then its fifth.
const argToolMapping = "tool_mapping"

// mappingTools bounds the tools a tool mapping names on both sides: a tool is
// 1 to mappingTools. It is the most tools a Prusa printer's firmware maps.
const mappingTools = 16

// checkToolMapping holds a tool mapping to the shape the firmware reads off
// START_PRINT: an object of tool lists, tools 1 to mappingTools on both sides,
// at least one printer tool for each file tool and none of them twice. null is
// no object and is refused. An empty object maps no tool and is sent as it is.
//
// A mapping out of shape is never sent: arguments.encode refuses it with
// ArgumentMalformed. The descriptor declares the argument opaque, so nothing
// above the driver could check it.
func checkToolMapping(raw string) error {
	var mapping map[string][]int
	if err := json.Unmarshal([]byte(raw), &mapping); err != nil || mapping == nil {
		return errors.New("the tool mapping is not an object of tool lists")
	}

	for key, tools := range mapping {
		from, err := strconv.Atoi(key)
		if err != nil || from < 1 || from > mappingTools {
			return fmt.Errorf("the tool mapping names file tool %q, and tools are 1 to %d", key, mappingTools)
		}

		if len(tools) == 0 {
			return fmt.Errorf("the tool mapping names no printer tool for file tool %d", from)
		}

		for at, tool := range tools {
			switch {
			case tool < 1 || tool > mappingTools:
				return fmt.Errorf("the tool mapping names printer tool %d, and tools are 1 to %d", tool, mappingTools)
			case slices.Contains(tools[:at], tool):
				return fmt.Errorf("the tool mapping names printer tool %d twice for file tool %d", tool, from)
			}
		}
	}

	return nil
}

// CheckArguments refuses a command whose J frame arguments the driver would
// refuse to encode, and sends nothing. The host asks it before a print's file
// is relayed, because only the driver can read an opaque argument such as
// tool_mapping. A G-code verb and a tool setter are encoded only when sent.
func (s *Session) CheckArguments(cmd connectorapi.Command) error {
	form, known := wireTable[cmd.Verb]
	if !known || form.gcode != nil || form.toolKey != "" {
		return nil
	}

	_, err := arguments{verb: cmd.Verb, declared: form.args, values: cmd.Args}.kwargs()

	return err
}
