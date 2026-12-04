// Package typegen 从扩展 manifest 生成 TypeScript、Go 与 Python 的类型与常量。
//
// 规则来源：typed-sdk 协议（core 仓库 spec/protocol/typed-sdk.md，冻结）。生成过程只读取 manifest，
// 不做任何 IO；文件落盘与 --check 比较由 CLI 负责。
package typegen

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/aicore-labs/ext/manifest"
)

// Kind 是解析后的 JSON Schema 节点类型。
type Kind int

// 支持的节点类型；其余构造统一降级为 KindAny。
const (
	KindAny Kind = iota
	KindString
	KindInteger
	KindNumber
	KindBoolean
	KindArray
	KindObject
	KindRecord
	KindEnum
	KindConst
)

// Type 是语言无关的类型描述。
type Type struct {
	Kind   Kind
	Name   string
	Item   *Type
	Fields []Field
	Values []string
}

// Field 是对象类型的一个属性。
//
// Plain 表示原始 key 本身是合法标识符；非 Plain 字段按 typed-sdk.md §3
// 降级为 Any/unknown，并保留清洗后的 Ident 供 Go/Python 使用。
type Field struct {
	Key      string
	Ident    string
	Type     *Type
	Required bool
	Plain    bool
}

// Named 是一个需要单独声明的嵌套对象类型。
type Named struct {
	Name string
	Type *Type
}

// factory 负责分配类型名并收集嵌套对象，保证同一文件内名称唯一。
type factory struct {
	used   map[string]int
	nested []Named
}

func newFactory() *factory {
	return &factory{used: make(map[string]int)}
}

// claim 预留一个顶层类型名。
func (f *factory) claim(name string) string {
	f.used[name] = 1
	return name
}

// unique 分配一个未被占用的名字；重名时追加 _2、_3。
func (f *factory) unique(name string) string {
	if name == "" {
		name = "Type"
	}
	if f.used[name] == 0 {
		f.used[name] = 1
		return name
	}
	f.used[name]++
	return fmt.Sprintf("%s_%d", name, f.used[name])
}

// schema 把 JSON Schema 片段解析为 Type；name 是该节点的候选类型名。
func (f *factory) schema(raw map[string]any, name string, top bool) *Type {
	if len(raw) == 0 {
		return &Type{Kind: KindAny}
	}
	if _, ok := raw["$ref"]; ok {
		return &Type{Kind: KindAny}
	}
	for _, combinator := range []string{"oneOf", "anyOf", "allOf"} {
		if _, ok := raw[combinator]; ok {
			return &Type{Kind: KindAny}
		}
	}
	if value, ok := raw["const"].(string); ok {
		return &Type{Kind: KindConst, Values: []string{value}}
	}
	kind, _ := raw["type"].(string)
	if kind == "" {
		return &Type{Kind: KindAny}
	}
	if values, ok := stringEnum(raw); ok {
		return &Type{Kind: KindEnum, Values: values}
	}
	switch kind {
	case "string":
		return &Type{Kind: KindString}
	case "integer":
		return &Type{Kind: KindInteger}
	case "number":
		return &Type{Kind: KindNumber}
	case "boolean":
		return &Type{Kind: KindBoolean}
	case "array":
		item, _ := raw["items"].(map[string]any)
		return &Type{Kind: KindArray, Item: f.schema(item, f.unique(name+"Item"), false)}
	case "object":
		return f.object(raw, name, top)
	default:
		return &Type{Kind: KindAny}
	}
}

func (f *factory) object(raw map[string]any, name string, top bool) *Type {
	properties, _ := raw["properties"].(map[string]any)
	additional, _ := raw["additionalProperties"].(bool)
	if len(properties) == 0 || additional {
		return &Type{Kind: KindRecord}
	}
	required := requiredSet(raw["required"])
	keys := sortedKeys(properties)
	seen := make(map[string]int, len(keys))
	fields := make([]Field, 0, len(keys))
	for _, key := range keys {
		plain := IsPlainIdentifier(key)
		ident := fieldIdent(key, seen)
		value := &Type{Kind: KindAny}
		if plain {
			child, _ := properties[key].(map[string]any)
			value = f.schema(child, f.unique(name+ident), false)
		}
		fields = append(fields, Field{Key: key, Ident: ident, Type: value, Required: required[key], Plain: plain})
	}
	item := &Type{Kind: KindObject, Name: name, Fields: fields}
	if !top {
		f.nested = append(f.nested, Named{Name: name, Type: item})
	}
	return item
}

// ExportIdent 按 typed-sdk.md §2 把源名称转换为导出标识符。
func ExportIdent(source string) string {
	var builder strings.Builder
	for _, segment := range splitSegments(source) {
		builder.WriteString(titleSegment(segment))
	}
	name := builder.String()
	if name == "" {
		return "X"
	}
	if first := rune(name[0]); !unicode.IsLetter(first) {
		name = "X" + name
	}
	return name
}

func splitSegments(source string) []string {
	return strings.FieldsFunc(source, func(r rune) bool {
		return !isASCIILetter(r) && !(r >= '0' && r <= '9')
	})
}

func titleSegment(segment string) string {
	if segment == "" {
		return ""
	}
	if strings.ToUpper(segment) == segment {
		segment = strings.ToLower(segment)
	}
	runes := []rune(segment)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func isASCIILetter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// IsPlainIdentifier 判断 key 是否为 [A-Za-z_][A-Za-z0-9_]*。
func IsPlainIdentifier(key string) bool {
	if key == "" {
		return false
	}
	for index, r := range key {
		if isASCIILetter(r) || r == '_' {
			continue
		}
		if index > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

func fieldIdent(key string, seen map[string]int) string {
	base := ExportIdent(key)
	seen[base]++
	if seen[base] == 1 {
		return base
	}
	return fmt.Sprintf("%s_%d", base, seen[base])
}

// SnakeUpper 把 CamelCase 标识符转换为 UPPER_SNAKE（用于 Python 常量名）。
func SnakeUpper(name string) string {
	var builder strings.Builder
	runes := []rune(name)
	for index, r := range runes {
		if unicode.IsUpper(r) && index > 0 {
			previous := runes[index-1]
			nextIsLower := index+1 < len(runes) && unicode.IsLower(runes[index+1])
			if unicode.IsLower(previous) || unicode.IsDigit(previous) || unicode.IsUpper(previous) && nextIsLower {
				builder.WriteByte('_')
			}
		}
		builder.WriteRune(unicode.ToUpper(r))
	}
	return builder.String()
}

var goKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true, "var": true,
}

// ValidGoPackageName 校验包名：小写标识符、可含数字与下划线、不是关键字。
func ValidGoPackageName(name string) bool {
	if name == "" || goKeywords[name] {
		return false
	}
	for index, r := range name {
		if r >= 'a' && r <= 'z' {
			continue
		}
		if index > 0 && (r >= '0' && r <= '9' || r == '_') {
			continue
		}
		return false
	}
	return true
}

func settingFieldType(setting manifest.Setting) *Type {
	switch setting.Type {
	case manifest.SettingNumber:
		return &Type{Kind: KindNumber}
	case manifest.SettingBoolean:
		return &Type{Kind: KindBoolean}
	case manifest.SettingSelect:
		values := make([]string, 0, len(setting.Options))
		for _, option := range setting.Options {
			values = append(values, option.Value)
		}
		if len(values) > 0 {
			return &Type{Kind: KindEnum, Values: values}
		}
	}
	return &Type{Kind: KindString}
}

func requiredSet(raw any) map[string]bool {
	required := make(map[string]bool)
	values, _ := raw.([]any)
	for _, value := range values {
		if name, ok := value.(string); ok {
			required[name] = true
		}
	}
	return required
}

func stringEnum(raw map[string]any) ([]string, bool) {
	values, ok := raw["enum"].([]any)
	if !ok || len(values) == 0 {
		return nil, false
	}
	out := make([]string, len(values))
	for index, value := range values {
		text, ok := value.(string)
		if !ok {
			return nil, false
		}
		out[index] = text
	}
	return out, true
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
