package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/schema"
)

// The errors of a Reverse.
var (
	// ErrVerbNotMapped means a command names a verb no row of the table
	// turns into a Fractal call.
	ErrVerbNotMapped = errors.New("no Fractal call carries this verb")
	// ErrArgMissing means a command lacks an argument the Fractal call needs.
	ErrArgMissing = errors.New("the command lacks an argument the Fractal call needs")
	// ErrArgInvalid means an argument of a command does not read as the type
	// of the Fractal parameter or property it fills.
	ErrArgInvalid = errors.New("an argument does not read as the type the Fractal call takes")
	// ErrVerbTwice means two rows of the table name one verb, so a command
	// could not say which call it is.
	ErrVerbTwice = errors.New("two rows of the mapping table name one verb")
)

// The state paths a printer below reads to with no row of the table: its name,
// which DeviceName1 carries.
const namePath = "/name"

// Reverse is the mapping table read the other way: a printer node below this
// server, as Fractal interfaces in the shadow, becomes the state patches of a
// device of this server, and a command to that device becomes a Fractal call.
//
// Nothing writes to a Reverse after Mapping.Reverse returns.
type Reverse struct {
	mapping *Mapping
	verbs   map[connectorapi.Capability]*reverseVerb
}

// reverseVerb is what one verb becomes: a method call, or a change of one
// property.
type reverseVerb struct {
	iface  *InterfaceMap
	method *MethodMap
	write  *PropertyMap
}

// Call is one Fractal call a command becomes. Method is empty for a change of
// one property, which Props then carries.
type Call struct {
	Interface fractal.InterfaceName
	Instance  fractal.InstanceID
	Method    fractal.MethodName
	Params    []json.RawMessage
	Props     fractal.Props
}

// Reverse returns the table read the other way. It refuses a table where two
// rows name one verb.
func (m *Mapping) Reverse() (*Reverse, error) {
	built := &Reverse{mapping: m, verbs: make(map[connectorapi.Capability]*reverseVerb)}

	add := func(verb string, one *reverseVerb) error {
		key := connectorapi.Capability(verb)
		if _, taken := built.verbs[key]; taken {
			return fmt.Errorf("%w: %s", ErrVerbTwice, verb)
		}

		built.verbs[key] = one

		return nil
	}

	for _, iface := range m.interfaces {
		for _, prop := range iface.Properties {
			if prop.Write == nil || prop.Write.Verb == "" {
				continue
			}

			if err := add(prop.Write.Verb, &reverseVerb{iface: iface, write: prop}); err != nil {
				return nil, err
			}
		}

		for _, method := range iface.Methods {
			if method.History {
				continue
			}

			if err := add(method.Verb, &reverseVerb{iface: iface, method: method}); err != nil {
				return nil, err
			}
		}
	}

	return built, nil
}

// Baseline returns every verb the table can carry, with its arguments.
func (r *Reverse) Baseline() connectorapi.Set {
	out := make(connectorapi.Set)

	for verb, one := range r.verbs {
		out[verb] = connectorapi.Value{Flag: true}

		if one.write != nil {
			out[connectorapi.ArgumentKey(verb, one.write.Write.Arg)] = argValue(one.write.property.Type(), true)

			if tool := one.write.Write.ToolArg; tool != "" {
				out[connectorapi.ArgumentKey(verb, tool)] = connectorapi.Value{
					Flag: true, Kind: connectorapi.KindInteger,
				}
			}

			continue
		}

		for _, arg := range one.method.Args {
			value := connectorapi.Value{Flag: true, Kind: connectorapi.KindString}
			if arg.Param != NoParam {
				param := one.method.method.Param(arg.Param)
				value = argValue(param.Type(), !arg.Optional && !param.Optional() && arg.Default == "")
			}

			value.Default = arg.Default
			out[connectorapi.ArgumentKey(verb, arg.Arg)] = value
		}
	}

	return out
}

// argValue is the descriptor of an argument that fills a Fractal value of one
// type.
func argValue(t schema.ValueType, required bool) connectorapi.Value {
	value := connectorapi.Value{Flag: true, Kind: connectorapi.KindString, Required: required}

	switch t.Kind() {
	case schema.TypeInt:
		value.Kind = connectorapi.KindInteger
	case schema.TypeFloat:
		value.Kind = connectorapi.KindNumber
	case schema.TypeBool:
		value.Kind = connectorapi.KindBoolean
	case schema.TypeString, schema.TypeEnum:
	}

	return value
}

// Verbs returns the verbs the interfaces of one node carry: has reports
// whether the node has an interface.
func (r *Reverse) Verbs(has func(fractal.InterfaceName) bool) []connectorapi.Capability {
	var out []connectorapi.Capability

	for verb, one := range r.verbs {
		if has(one.iface.Name) {
			out = append(out, verb)
		}
	}

	slices.Sort(out)

	return out
}

// Command returns the Fractal call one command becomes.
func (r *Reverse) Command(cmd connectorapi.Command) (Call, error) {
	one, ok := r.verbs[cmd.Verb]
	if !ok {
		return Call{}, fmt.Errorf("%w: %s", ErrVerbNotMapped, cmd.Verb)
	}

	if one.write != nil {
		return one.writeCall(cmd.Args)
	}

	return one.methodCall(cmd.Args)
}

// writeCall builds the change of one property.
func (v *reverseVerb) writeCall(args map[string]string) (Call, error) {
	write := v.write.Write

	text, given := args[write.Arg]
	if !given {
		return Call{}, fmt.Errorf("%w: %s", ErrArgMissing, write.Arg)
	}

	value := rawNull
	if text != write.NullAs || write.NullAs == "" || !v.write.property.Nullable() {
		var err error
		if value, err = typed(v.write.property.Type(), text); err != nil {
			return Call{}, fmt.Errorf("%w: %s: %w", ErrArgInvalid, write.Arg, err)
		}
	}

	instance, err := v.instanceOf(args[write.ToolArg])
	if err != nil {
		return Call{}, err
	}

	return Call{
		Interface: v.iface.Name, Instance: instance,
		Props: fractal.Props{v.write.Name: value},
	}, nil
}

// instanceOf returns the instance a command reaches: the head its tool
// argument names, counted from 1, or the first instance.
func (v *reverseVerb) instanceOf(tool string) (fractal.InstanceID, error) {
	if tool == "" || v.iface.Per == "" {
		return v.iface.InstanceID(1), nil
	}

	head, err := strconv.Atoi(tool)
	if err != nil || head < 0 {
		return "", fmt.Errorf("%w: the tool %q is no head", ErrArgInvalid, tool)
	}

	return v.iface.InstanceID(head + 1), nil
}

// methodCall builds one method call from the arguments of a command.
func (v *reverseVerb) methodCall(args map[string]string) (Call, error) {
	method := v.method.method
	params := make([]json.RawMessage, method.NumParams())

	for _, arg := range v.method.Args {
		if len(arg.Letters) > 0 {
			// No letters means all of them, as a bare G28 homes every axis.
			text := args[arg.Arg]
			for _, letter := range arg.Letters {
				set := text == "" || strings.Contains(text, letter.Letter)
				params[letter.Param] = json.RawMessage(strconv.FormatBool(set))
			}

			continue
		}

		text, given := args[arg.Arg]
		if !given || arg.Param == NoParam {
			continue
		}

		value, err := v.paramOf(arg, text)
		if err != nil {
			return Call{}, fmt.Errorf("%w: %s: %w", ErrArgInvalid, arg.Arg, err)
		}

		params[arg.Param] = value
	}

	// A missing parameter at the end is left out. One in the middle, or one
	// the method needs, refuses the command.
	for len(params) > 0 && params[len(params)-1] == nil && method.Param(len(params)-1).Optional() {
		params = params[:len(params)-1]
	}

	for i, value := range params {
		if value == nil {
			return Call{}, fmt.Errorf("%w: %s", ErrArgMissing, method.Param(i).Name())
		}
	}

	return Call{
		Interface: v.iface.Name, Instance: v.iface.InstanceID(1), Method: v.method.Name, Params: params,
	}, nil
}

// paramOf converts the text of one argument into the value of its parameter.
func (v *reverseVerb) paramOf(arg ArgMap, text string) (json.RawMessage, error) {
	if arg.URL && !strings.Contains(text, "://") {
		text = "file:///" + strings.TrimPrefix(text, "/")
	}

	if arg.Enum != "" {
		if table := v.iface.tableOf(arg.Enum); table != nil {
			if value, known := table.values[strings.ToUpper(text)]; known {
				text = value
			}
		}
	}

	return typed(v.method.method.Param(arg.Param).Type(), text)
}

// tableOf returns the value table an argument names, through any property
// of the interface that uses it.
func (i *InterfaceMap) tableOf(name string) *valueTable {
	for _, prop := range i.Properties {
		if prop.table != nil && prop.table.name == name {
			return prop.table
		}
	}

	return nil
}

// typed converts the text of an argument into a JSON value of one type.
func typed(t schema.ValueType, text string) (json.RawMessage, error) {
	var value json.RawMessage

	switch t.Kind() {
	case schema.TypeInt:
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, fmt.Errorf("read %q as a number: %w", text, err)
		}

		value = schema.RawInt(int64(number))
	case schema.TypeFloat:
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, fmt.Errorf("read %q as a number: %w", text, err)
		}

		if value, err = schema.RawFloat(number); err != nil {
			return nil, fmt.Errorf("write %q as a number: %w", text, err)
		}
	case schema.TypeBool:
		flag, err := strconv.ParseBool(text)
		if err != nil {
			return nil, fmt.Errorf("read %q as true or false: %w", text, err)
		}

		value = json.RawMessage(strconv.FormatBool(flag))
	case schema.TypeString, schema.TypeEnum:
		value = jsonString(text)
	}

	if err := t.Check(value, false); err != nil {
		return nil, fmt.Errorf("check %q: %w", text, err)
	}

	return value, nil
}

// Identity returns the identity of a printer node from its Device1 and
// UpgradableDevice1 properties. read returns one property of the node's first
// instance of an interface.
func (r *Reverse) Identity(
	read func(fractal.InterfaceName, fractal.PropertyName) json.RawMessage,
) connectorapi.Identity {
	var out connectorapi.Identity

	for _, iface := range r.mapping.interfaces {
		for _, prop := range iface.Properties {
			text, err := schema.ReadString(read(iface.Name, prop.Name))
			if prop.Field == "" || err != nil {
				continue
			}

			switch prop.Field {
			case "vendor":
				out.Vendor = text
			case "model":
				out.Model = text
			case "serial":
				out.Serial = text
			case "firmware":
				out.Firmware = connectorapi.NewFirmwareLabel(text)
			}
		}
	}

	return out
}

// State returns the state patches of one interface instance of a printer
// node, from its properties as the shadow holds them. A property the table
// reads from no state path gives no patch, and a value the table cannot read
// back is null.
func (r *Reverse) State(
	name fractal.InterfaceName, instance fractal.InstanceID, props fractal.Props,
) []connectorapi.StatePatch {
	iface, ok := r.mapping.byName[name]
	if !ok {
		return nil
	}

	tool, ok := toolOf(iface, instance)
	if !ok {
		return nil
	}

	var out []connectorapi.StatePatch

	if tool != "" {
		kind := connectorapi.ToolTypeHead
		if iface.Per == perSlot {
			kind = connectorapi.ToolTypeFeederSlot
		}

		out = append(
			out,
			connectorapi.StatePatch{
				Path:  connectorapi.ToolPath(tool, connectorapi.ToolEnabled),
				Value: json.RawMessage("true"),
			},
			connectorapi.StatePatch{Path: connectorapi.ToolPath(tool, connectorapi.ToolType), Value: jsonString(kind)},
		)
	}

	for _, prop := range slices.Sorted(maps.Keys(props)) {
		mapped, known := iface.byProp[prop]
		if !known {
			continue
		}

		path := mapped.statePath(tool)
		if path == "" {
			continue
		}

		value := mapped.back(props[prop])

		// A printer keeps the number of its last print after the print ends,
		// and the host ends the print's row on the reading that still names
		// it. PrintJob1 reads null outside a print, so a null number keeps
		// the one before.
		if path == connectorapi.JobIDPath && schema.IsNull(value) {
			continue
		}

		out = append(out, connectorapi.StatePatch{Path: path, Value: value})
	}

	return out
}

// toolOf returns the tool of the state tree that one instance of an
// interface with one instance per head or slot names, and empty for an
// interface with one instance per device. A slot sits on head 0.
func toolOf(iface *InterfaceMap, instance fractal.InstanceID) (connectorapi.ToolID, bool) {
	if iface.Per == "" {
		return "", true
	}

	number, err := strconv.Atoi(string(instance))
	if err != nil || number < 1 {
		return "", false
	}

	if iface.Per == perSlot {
		return connectorapi.ToolID(string(firstHead) + "." + strconv.Itoa(number-1)), true
	}

	return connectorapi.ToolID(strconv.Itoa(number - 1)), true
}

// statePath returns the path of the state tree a property is read back into,
// and empty for a property that has none.
func (p *PropertyMap) statePath(tool connectorapi.ToolID) string {
	switch {
	case p.State != "":
		return strings.ReplaceAll(p.State, toolPlaceholder, string(tool))
	case p.Field == "name":
		return namePath
	case p.Derive == deriveHeadMaterial:
		return connectorapi.ToolPath(tool, connectorapi.MaterialAbbreviation)
	}

	return ""
}

// back converts one property value into the value of its state path. A value
// of an enumeration becomes the word the table gives it. A value the table
// names no word for is null.
func (p *PropertyMap) back(value json.RawMessage) json.RawMessage {
	if schema.IsNull(value) {
		if p.ZeroAsNull {
			return json.RawMessage("0")
		}

		return rawNull
	}

	if p.table == nil {
		return value
	}

	word, err := schema.ReadString(value)
	if err != nil {
		return rawNull
	}

	if back, ok := p.table.backward(word); ok {
		return jsonString(back)
	}

	return rawNull
}

// PrinterState returns the word a printer reports at /state for one value of
// PrinterState, as Printer1.state is read back. It is empty for a value the
// enumeration does not have.
func (r *Reverse) PrinterState(value string) string {
	table, ok := r.mapping.enums[printerStateTable]
	if !ok {
		return ""
	}

	word, _ := table.backward(value)

	return word
}

// backward returns the word a device reports for one value of the
// enumeration: the word the table names in "reverse", or else the word that
// converts to the value and is spelt as it is.
func (t *valueTable) backward(value string) (string, bool) {
	if word, ok := t.reverse[value]; ok {
		return word, true
	}

	if t.values[value] == value {
		return value, true
	}

	return "", false
}
