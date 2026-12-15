// Package virtualname 实现虚拟曲库服务端有限命名语言，不依赖音频读取或数据库。
package virtualname

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Scope 约束表达式可读取的字段；发行、碟片、曲目依次包含上级字段。
type Scope uint8

const (
	Release Scope = iota
	Disc
	Track
)

type FieldKind uint8

const (
	Text FieldKind = iota
	Integer
	Boolean
)

type Field struct {
	Scope Scope
	Kind  FieldKind
}

// Registry 由生产管理数据适配层提供，仅注册已核实可用的字段。
type Registry map[string]Field
type Values map[string]any

type node struct {
	kind     byte // l: 字面；f: 字段；c: 单层条件
	text     string
	field    Field
	width    int
	fallback string
	children []node
}
type Template struct {
	scope    Scope
	segments [][]node
}

const maxTemplateBytes = 4096
const maxNodes = 256
const maxSegments = 16

func asciiLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func fieldName(s string) bool {
	a, b, ok := strings.Cut(s, ".")
	if !ok || a == "" || b == "" {
		return false
	}
	for _, part := range []string{a, b} {
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c == '_') {
				return false
			}
		}
	}
	return true
}
func lookup(reg Registry, scope Scope, name string) (Field, error) {
	f, ok := reg[name]
	if !fieldName(name) || !ok || f.Scope > scope || f.Kind > Boolean {
		return Field{}, fmt.Errorf("未知字段或作用域错误：%s", name)
	}
	return f, nil
}
func expression(reg Registry, scope Scope, token string) (node, error) {
	head, raw, has := strings.Cut(token, "|")
	name, format, formatted := strings.Cut(head, ":")
	f, err := lookup(reg, scope, name)
	if err != nil {
		return node{}, err
	}
	n := node{kind: 'f', text: name, field: f}
	if formatted {
		if f.Kind != Integer || len(format) != 2 || format[0] != '0' || format[1] < '1' || format[1] > '6' {
			return node{}, fmt.Errorf("不支持的字段格式：%s", head)
		}
		n.width = int(format[1] - '0')
	}
	if has {
		if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' || json.Unmarshal([]byte(raw), &n.fallback) != nil {
			return node{}, fmt.Errorf("默认值必须是 JSON 字符串：%s", name)
		}
	}
	return n, nil
}

// Compile 在查询范围之前校验语法和全部静态分支，空库同样拒绝非法模板。
func Compile(reg Registry, scope Scope, src string) (*Template, error) {
	if scope > Track || src == "" || len(src) > maxTemplateBytes || !utf8.ValidString(src) {
		return nil, fmt.Errorf("模板为空、编码或长度无效")
	}
	if src[0] == '/' || src[0] == '\\' || len(src) >= 2 && asciiLetter(src[0]) && src[1] == ':' {
		return nil, fmt.Errorf("仅允许相对路径")
	}
	t := &Template{scope: scope}
	var root []node
	var current *[]node = &root
	var literal strings.Builder
	count := 0
	inCondition := false
	push := func(n node) error {
		count++
		if count > maxNodes {
			return fmt.Errorf("模板节点超过 %d", maxNodes)
		}
		*current = append(*current, n)
		return nil
	}
	flush := func() error {
		if literal.Len() == 0 {
			return nil
		}
		s := literal.String()
		literal.Reset()
		if strings.ContainsAny(s, "\\\x00") {
			return fmt.Errorf("禁止字面反斜杠或 NUL")
		}
		return push(node{kind: 'l', text: s})
	}
	finish := func() error {
		if err := flush(); err != nil {
			return err
		}
		if inCondition {
			return fmt.Errorf("条件不能跨目录组件或缺少结束符")
		}
		if len(root) == 0 {
			return fmt.Errorf("空目录组件")
		}
		if err := validateStatic(root, scope); err != nil {
			return err
		}
		t.segments = append(t.segments, root)
		if len(t.segments) > maxSegments {
			return fmt.Errorf("目录深度超过 %d", maxSegments)
		}
		root = nil
		current = &root
		return nil
	}
	for i := 0; i < len(src); {
		if strings.HasPrefix(src[i:], "{{") {
			literal.WriteByte('{')
			i += 2
			continue
		}
		if strings.HasPrefix(src[i:], "}}") {
			literal.WriteByte('}')
			i += 2
			continue
		}
		switch src[i] {
		case '/':
			if scope != Release || inCondition {
				return nil, fmt.Errorf("不允许在此使用目录分隔符")
			}
			if err := finish(); err != nil {
				return nil, err
			}
			i++
		case '}':
			return nil, fmt.Errorf("未转义右花括号，位置 %d", i)
		case '{':
			if err := flush(); err != nil {
				return nil, err
			}
			j := i + 1
			quoted, escaped := false, false
			for ; j < len(src); j++ {
				c := src[j]
				if escaped {
					escaped = false
					continue
				}
				if quoted && c == '\\' {
					escaped = true
					continue
				}
				if c == '"' {
					quoted = !quoted
					continue
				}
				if !quoted && c == '}' {
					break
				}
			}
			if j == len(src) {
				return nil, fmt.Errorf("表达式未闭合，位置 %d", i)
			}
			token := src[i+1 : j]
			i = j + 1
			if strings.HasPrefix(token, "?") {
				if inCondition {
					return nil, fmt.Errorf("不支持条件嵌套")
				}
				name := token[1:]
				f, err := lookup(reg, scope, name)
				if err != nil {
					return nil, err
				}
				if err = push(node{kind: 'c', text: name, field: f}); err != nil {
					return nil, err
				}
				current = &root[len(root)-1].children
				inCondition = true
			} else if token == "/" {
				if !inCondition {
					return nil, fmt.Errorf("多余结束条件")
				}
				current = &root
				inCondition = false
			} else {
				n, err := expression(reg, scope, token)
				if err != nil {
					return nil, err
				}
				if err = push(n); err != nil {
					return nil, err
				}
			}
		default:
			literal.WriteByte(src[i])
			i++
		}
	}
	if err := finish(); err != nil {
		return nil, err
	}
	return t, nil
}

var audioExtensions = []string{".flac", ".wav", ".wave", ".mp3", ".m4a", ".aac", ".alac", ".ogg", ".opus", ".aif", ".aiff", ".ape", ".wv", ".dsf", ".dff", ".wma", ".mp4", ".mka"}

func HasAudioExtension(s string) bool {
	s = strings.ToLower(strings.TrimRight(s, " ."))
	for _, ext := range audioExtensions {
		if strings.HasSuffix(s, ext) {
			return true
		}
	}
	return false
}

// 有限自动机仅保存扩展名前缀及去尾点空格后的匹配结果；多个条件不产生指数级分支。
type suffixState struct {
	suffix    string
	extension bool
	head      uint8
	nonDots   bool
	nonempty  bool
}
type states map[suffixState]struct{}

func appendStatic(in states, s string) (states, error) {
	for _, r := range strings.ToLower(s) {
		out := make(states, len(in))
		for v := range in {
			if v.head == 1 && r == ':' {
				return nil, fmt.Errorf("字面盘符路径不允许")
			}
			tail := v.suffix + string(r)
			v.suffix = ""
			extMatch := false
			for _, ext := range audioExtensions {
				for i := 1; i <= len(ext); i++ {
					p := ext[:i]
					if strings.HasSuffix(tail, p) {
						if len(p) > len(v.suffix) {
							v.suffix = p
						}
						if p == ext {
							extMatch = true
						}
					}
				}
			}
			if r != ' ' && r != '.' {
				v.extension = extMatch
				v.nonDots = true
			}
			if v.head == 0 && r >= 'a' && r <= 'z' {
				v.head = 1
			} else {
				v.head = 2
			}
			v.nonempty = true
			out[v] = struct{}{}
		}
		in = out
	}
	return in, nil
}
func joinStates(a, b states) states {
	out := make(states, len(a)+len(b))
	for v := range a {
		out[v] = struct{}{}
	}
	for v := range b {
		out[v] = struct{}{}
	}
	return out
}
func staticWalk(ns []node, in states) (states, error) {
	for _, n := range ns {
		var err error
		switch n.kind {
		case 'l':
			in, err = appendStatic(in, n.text)
		case 'f':
			var a, b states
			a, err = appendStatic(in, n.fallback)
			if err == nil {
				b, err = appendStatic(in, "\uFFFD")
				in = joinStates(a, b)
			}
		case 'c':
			var yes states
			yes, err = staticWalk(n.children, in)
			in = joinStates(in, yes)
		}
		if err != nil {
			return nil, err
		}
	}
	return in, nil
}
func validateStatic(ns []node, scope Scope) error {
	out, err := staticWalk(ns, states{suffixState{}: {}})
	if err != nil {
		return err
	}
	for s := range out {
		if scope == Track && s.extension {
			return fmt.Errorf("文件模板不能包含音频扩展名（包括条件或默认值）")
		}
		if s.nonempty && !s.nonDots {
			return fmt.Errorf("路径组件不能仅含点或空格")
		}
	}
	return nil
}

func value(n node, values Values) (string, bool, error) {
	v := values[n.text]
	if v == nil {
		return "", false, nil
	}
	switch n.field.Kind {
	case Text:
		s, ok := v.(string)
		if !ok {
			return "", false, fmt.Errorf("字段类型不符：%s", n.text)
		}
		return s, s != "", nil
	case Integer:
		i, ok := v.(int64)
		if !ok {
			return "", false, fmt.Errorf("字段类型不符：%s", n.text)
		}
		if n.width > 0 {
			return fmt.Sprintf("%0*d", n.width, i), true, nil
		}
		return strconv.FormatInt(i, 10), true, nil
	case Boolean:
		b, ok := v.(bool)
		if !ok {
			return "", false, fmt.Errorf("字段类型不符：%s", n.text)
		}
		return strconv.FormatBool(b), true, nil
	}
	return "", false, fmt.Errorf("无效字段类型")
}
func render(ns []node, values Values) (string, error) {
	var b strings.Builder
	for _, n := range ns {
		if n.kind == 'l' {
			b.WriteString(n.text)
			continue
		}
		s, known, err := value(n, values)
		if err != nil {
			return "", err
		}
		if n.kind == 'c' {
			if known && (n.field.Kind != Boolean || s == "true") {
				s, err = render(n.children, values)
				if err != nil {
					return "", err
				}
				b.WriteString(s)
			}
		} else {
			if !known {
				s = n.fallback
			}
			b.WriteString(s)
		}
	}
	return b.String(), nil
}

// Render 返回尚未清理的组件，而不是可发布路径；必须由后续平台安全及全局分配层校验。
func (t *Template) Render(values Values) ([]string, error) {
	if t == nil || len(t.segments) == 0 {
		return nil, fmt.Errorf("缺少已编译模板")
	}
	out := make([]string, 0, len(t.segments))
	for _, ns := range t.segments {
		s, err := render(ns, values)
		if err != nil {
			return nil, err
		}
		if s == "" && t.scope == Release {
			optional := true
			for _, n := range ns {
				optional = optional && n.kind == 'c'
			}
			if optional {
				continue
			}
		}
		if strings.Trim(s, " .") == "" {
			return nil, fmt.Errorf("展开后组件为空")
		}
		if t.scope == Track && HasAudioExtension(s) {
			return nil, fmt.Errorf("实际文件名已含音频扩展名")
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("目录不能全部省略")
	}
	return out, nil
}
