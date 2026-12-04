package typegen

import (
	"fmt"
	"strconv"
	"strings"
)

// generatePython 输出 _types.py：TypedDict、字面量类型、常量与 __all__。
func generatePython(model *Model) ([]byte, error) {
	var builder strings.Builder
	names := make([]string, 0, len(model.Nested)*2+len(model.Methods)+16)
	builder.WriteString("# " + Notice + "\n\n")
	builder.WriteString("from __future__ import annotations\n\n")
	builder.WriteString("from typing import Any, Dict, List, Literal, TypedDict, Union\n\n")

	for _, named := range orderedTypes(model) {
		names = append(names, writePyNamed(&builder, named.Name, named.Type)...)
	}

	builder.WriteString("class ExtensionSettings(TypedDict):\n")
	if len(model.Settings) == 0 {
		builder.WriteString("    pass\n")
	}
	seen := make(map[string]int, len(model.Settings))
	for _, member := range model.Settings {
		fmt.Fprintf(&builder, "    %s: %s\n", pyFieldName(member.Name, member.Ident, seen), pyType(member.First))
	}
	builder.WriteString("\n")
	names = append(names, "ExtensionSettings")

	names = append(names, writePyConstants(&builder, model)...)
	writerPyAll(&builder, names)
	return []byte(builder.String()), nil
}

// writePyNamed 返回本次声明的类/别名字称，供 __all__ 使用。
func writePyNamed(builder *strings.Builder, name string, item *Type) []string {
	if item.Kind != KindObject {
		fmt.Fprintf(builder, "%s = %s\n\n", name, pyType(item))
		return []string{name}
	}
	required, optional := splitPyFields(item.Fields)
	if len(optional) == 0 {
		writePyClass(builder, name, required, false)
		return []string{name}
	}
	if len(required) == 0 {
		writePyClass(builder, name, optional, true)
		return []string{name}
	}
	writePyClass(builder, name, required, false)
	writePyClass(builder, name+"Optional", optional, true)
	return []string{name, name + "Optional"}
}

func splitPyFields(fields []Field) (required, optional []Field) {
	for _, field := range fields {
		if field.Required {
			required = append(required, field)
			continue
		}
		optional = append(optional, field)
	}
	return required, optional
}

func writePyClass(builder *strings.Builder, name string, fields []Field, totalFalse bool) {
	header := "class " + name + "(TypedDict"
	if totalFalse {
		header += ", total=False"
	}
	builder.WriteString(header + "):\n")
	if len(fields) == 0 {
		builder.WriteString("    pass\n")
	}
	seen := make(map[string]int, len(fields))
	for _, field := range fields {
		fmt.Fprintf(builder, "    %s: %s\n", pyFieldName(field.Key, field.Ident, seen), pyType(field.Type))
		if !field.Plain {
			fmt.Fprintf(builder, "    # JSON key: %s\n", strconv.Quote(field.Key))
		}
	}
	builder.WriteString("\n")
}

func pyFieldName(key, ident string, seen map[string]int) string {
	name := ident
	if IsPlainIdentifier(key) {
		name = key
	}
	seen[name]++
	if seen[name] > 1 {
		return fmt.Sprintf("%s_%d", name, seen[name])
	}
	return name
}

func pyType(item *Type) string {
	switch item.Kind {
	case KindString:
		return "str"
	case KindInteger:
		return "int"
	case KindNumber:
		return "float"
	case KindBoolean:
		return "bool"
	case KindArray:
		return "List[" + pyType(item.Item) + "]"
	case KindObject:
		return pyObjectRef(item)
	case KindRecord:
		return "Dict[str, Any]"
	case KindEnum, KindConst:
		quoted := make([]string, len(item.Values))
		for index, value := range item.Values {
			quoted[index] = strconv.Quote(value)
		}
		return "Literal[" + strings.Join(quoted, ", ") + "]"
	default:
		return "Any"
	}
}

func pyObjectRef(item *Type) string {
	required, optional := splitPyFields(item.Fields)
	if len(required) > 0 && len(optional) > 0 {
		return "Union[" + item.Name + ", " + item.Name + "Optional]"
	}
	return item.Name
}

func writePyConstants(builder *strings.Builder, model *Model) []string {
	names := make([]string, 0, len(model.Methods)+len(model.Events)+len(model.Tools)+len(model.Settings))
	write := func(prefix string, members []Member) {
		for _, member := range members {
			name := prefix + SnakeUpper(member.Ident)
			fmt.Fprintf(builder, "%s = %s\n", name, strconv.Quote(member.Name))
			names = append(names, name)
		}
	}
	write("METHOD_", model.Methods)
	write("EVENT_", model.Events)
	write("TOOL_", model.Tools)
	write("SETTING_", model.Settings)
	builder.WriteString("\n")
	return names
}

func writerPyAll(builder *strings.Builder, names []string) {
	builder.WriteString("__all__ = [\n")
	for _, name := range names {
		fmt.Fprintf(builder, "    %s,\n", strconv.Quote(name))
	}
	builder.WriteString("]\n")
}
