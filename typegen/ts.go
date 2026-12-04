package typegen

import (
	"fmt"
	"strings"
)

// generateTS 输出 extension-types.ts：interface + 字面量联合，无运行时副作用。
func generateTS(model *Model) ([]byte, error) {
	var builder strings.Builder
	builder.WriteString("// " + Notice + "\n\n")

	for _, named := range topLevelTypes(model) {
		writeTSNamed(&builder, named.Name, named.Type)
	}

	writeTSRecord(&builder, "ExtensionMethods", model.Methods, func(member Member) string {
		return fmt.Sprintf("{ params: %s; result: %s }", member.Ident+"Params", member.Ident+"Result")
	})
	writeTSRecord(&builder, "ExtensionEvents", model.Events, func(member Member) string {
		return member.Ident + "Event"
	})
	writeTSRecord(&builder, "ExtensionTools", model.Tools, func(member Member) string {
		return fmt.Sprintf("{ args: %s; result: %s }", member.Ident+"Args", member.Ident+"Output")
	})

	builder.WriteString("export interface ExtensionSettings {\n")
	for _, member := range model.Settings {
		fmt.Fprintf(&builder, "  %s: %s\n", tsPropertyName(member.Name), tsType(member.First))
	}
	builder.WriteString("}\n\n")

	builder.WriteString("export interface ExtensionSchema {\n")
	builder.WriteString("  methods: ExtensionMethods\n")
	builder.WriteString("  events: ExtensionEvents\n")
	builder.WriteString("  tools: ExtensionTools\n")
	builder.WriteString("  settings: ExtensionSettings\n")
	builder.WriteString("}\n\n")

	builder.WriteString("export type MethodName = keyof ExtensionMethods\n")
	builder.WriteString("export type EventName = keyof ExtensionEvents\n")
	builder.WriteString("export type ToolName = keyof ExtensionTools\n")
	builder.WriteString("export type SettingName = keyof ExtensionSettings\n\n")

	builder.WriteString("export const SCHEMA_VERSION = 1\n")
	return []byte(builder.String()), nil
}

func writeTSRecord(builder *strings.Builder, name string, members []Member, entry func(Member) string) {
	if len(members) == 0 {
		fmt.Fprintf(builder, "export interface %s {}\n\n", name)
		return
	}
	fmt.Fprintf(builder, "export interface %s {\n", name)
	for _, member := range members {
		fmt.Fprintf(builder, "  %s: %s\n", quoteTS(member.Name), entry(member))
	}
	builder.WriteString("}\n\n")
}

func writeTSNamed(builder *strings.Builder, name string, item *Type) {
	if item.Kind == KindObject {
		fmt.Fprintf(builder, "export interface %s {\n", name)
		for _, field := range item.Fields {
			optional := ""
			if !field.Required {
				optional = "?"
			}
			fmt.Fprintf(builder, "  %s%s: %s\n", tsPropertyName(field.Key), optional, tsType(field.Type))
		}
		builder.WriteString("}\n\n")
		return
	}
	fmt.Fprintf(builder, "export type %s = %s\n\n", name, tsType(item))
}

// tsPropertyName ?? key ????????????JSON ??? key ?????
// ???????? key??????????
func tsPropertyName(key string) string {
	if IsPlainIdentifier(key) {
		return key
	}
	return quoteTS(key)
}

func tsType(item *Type) string {
	switch item.Kind {
	case KindString:
		return "string"
	case KindInteger, KindNumber:
		return "number"
	case KindBoolean:
		return "boolean"
	case KindArray:
		element := tsType(item.Item)
		if strings.Contains(element, " | ") {
			element = "(" + element + ")"
		}
		return element + "[]"
	case KindObject:
		return tsObjectLiteral(item)
	case KindRecord:
		return "Record<string, unknown>"
	case KindEnum, KindConst:
		quoted := make([]string, len(item.Values))
		for index, value := range item.Values {
			quoted[index] = quoteTS(value)
		}
		return strings.Join(quoted, " | ")
	default:
		return "unknown"
	}
}

func tsObjectLiteral(item *Type) string {
	if len(item.Fields) == 0 {
		return "Record<string, unknown>"
	}
	parts := make([]string, len(item.Fields))
	for index, field := range item.Fields {
		optional := ""
		if !field.Required {
			optional = "?"
		}
		parts[index] = fmt.Sprintf("%s%s: %s", tsPropertyName(field.Key), optional, tsType(field.Type))
	}
	return "{ " + strings.Join(parts, "; ") + " }"
}

func quoteTS(text string) string {
	var builder strings.Builder
	builder.WriteByte('\'')
	for _, r := range text {
		switch r {
		case '\\':
			builder.WriteString(`\\`)
		case '\'':
			builder.WriteString(`\'`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f || r == '\u2028' || r == '\u2029' {
				fmt.Fprintf(&builder, `\u%04x`, r)
				continue
			}
			builder.WriteRune(r)
		}
	}
	builder.WriteByte('\'')
	return builder.String()
}
