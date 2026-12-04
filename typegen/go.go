package typegen

import (
	"fmt"
	"go/format"
	"strconv"
	"strings"
)

// generateGo 输出 types_gen.go：包声明、struct、常量与 MethodNames。
func generateGo(model *Model, packageName string) ([]byte, error) {
	var builder strings.Builder
	builder.WriteString("// " + Notice + "\n\n")
	builder.WriteString("package " + packageName + "\n\n")

	for _, named := range orderedTypes(model) {
		writeGoNamed(&builder, named.Name, named.Type)
	}
	writeGoSettings(&builder, model)
	writeGoConstants(&builder, model)

	formatted, err := format.Source([]byte(builder.String()))
	if err != nil {
		return nil, fmt.Errorf("format generated Go: %w", err)
	}
	return formatted, nil
}

// goTag 生成 json struct tag；key 含反引号时退化为解释型字符串字面量。
func goTag(content string) string {
	tag := "json:" + strconv.Quote(content)
	if strings.Contains(tag, "`") {
		return strconv.Quote(tag)
	}
	return "`" + tag + "`"
}

func writeGoNamed(builder *strings.Builder, name string, item *Type) {
	if item.Kind == KindObject {
		fmt.Fprintf(builder, "type %s struct {\n", name)
		for _, field := range item.Fields {
			tag := field.Key
			if !field.Required {
				tag += ",omitempty"
			}
			fmt.Fprintf(builder, "\t%s %s %s\n", field.Ident, goType(field.Type), goTag(tag))
		}
		builder.WriteString("}\n\n")
		return
	}
	fmt.Fprintf(builder, "type %s = %s\n\n", name, goType(item))
}

func writeGoSettings(builder *strings.Builder, model *Model) {
	if len(model.Settings) == 0 {
		builder.WriteString("type ExtensionSettings struct{}\n\n")
		return
	}
	builder.WriteString("type ExtensionSettings struct {\n")
	for _, member := range model.Settings {
		fmt.Fprintf(builder, "\t%s %s %s\n", member.Ident, goType(member.First), goTag(member.Name))
	}
	builder.WriteString("}\n\n")
}

func writeGoConstants(builder *strings.Builder, model *Model) {
	type constant struct {
		name  string
		value string
	}
	constants := make([]constant, 0, len(model.Methods)+len(model.Events)+len(model.Tools)+len(model.Settings))
	for _, member := range model.Methods {
		constants = append(constants, constant{"Method" + member.Ident, member.Name})
	}
	for _, member := range model.Events {
		constants = append(constants, constant{"Event" + member.Ident, member.Name})
	}
	for _, member := range model.Tools {
		constants = append(constants, constant{"Tool" + member.Ident, member.Name})
	}
	for _, member := range model.Settings {
		constants = append(constants, constant{"Setting" + member.Ident, member.Name})
	}
	if len(constants) > 0 {
		builder.WriteString("const (\n")
		for _, item := range constants {
			fmt.Fprintf(builder, "\t%s = %s\n", item.name, strconv.Quote(item.value))
		}
		builder.WriteString(")\n\n")
	}

	builder.WriteString("var MethodNames = []string{")
	if len(model.Methods) == 0 {
		builder.WriteString("}\n")
		return
	}
	builder.WriteString("\n")
	for _, member := range model.Methods {
		fmt.Fprintf(builder, "\t%s,\n", strconv.Quote(member.Name))
	}
	builder.WriteString("}\n")
}

func goType(item *Type) string {
	switch item.Kind {
	case KindString:
		return "string"
	case KindInteger:
		return "int64"
	case KindNumber:
		return "float64"
	case KindBoolean:
		return "bool"
	case KindArray:
		return "[]" + goType(item.Item)
	case KindObject:
		return item.Name
	case KindRecord:
		return "map[string]any"
	case KindEnum, KindConst:
		return "string"
	default:
		return "any"
	}
}
