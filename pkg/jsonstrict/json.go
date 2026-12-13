package jsonstrict

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"
)

// Validate 校验单个 JSON 值：UTF-8 合法、嵌套不超过 64 层、
// 对象键不重复、没有尾随内容；allowNull 控制顶层 null 是否可接受。
// 它不负责字段模式，严格字段集由 Decode/Object 继续检查。
func Validate(b []byte, allowNull bool) error {
	if !utf8.Valid(b) {
		return fmt.Errorf("invalid UTF-8 JSON")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var value func(int) error
	value = func(depth int) error {
		if depth > 64 {
			return fmt.Errorf("JSON nesting exceeds 64")
		}
		t, err := d.Token()
		if err != nil {
			return err
		}
		if t == nil && !allowNull {
			return fmt.Errorf("input null is not allowed")
		}
		if delim, ok := t.(json.Delim); ok {
			switch delim {
			case '{':
				seen := make(map[string]bool)
				for d.More() {
					key, err := d.Token()
					if err != nil {
						return err
					}
					name, ok := key.(string)
					if !ok || seen[name] {
						return fmt.Errorf("duplicate or invalid JSON key: %v", key)
					}
					seen[name] = true
					if err := value(depth + 1); err != nil {
						return err
					}
				}
			case '[':
				for d.More() {
					if err := value(depth + 1); err != nil {
						return err
					}
				}
			default:
				return fmt.Errorf("unexpected JSON delimiter")
			}
			_, err = d.Token()
			return err
		}
		return nil
	}
	if err := value(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("expected exactly one JSON value")
	}
	return nil
}

// Decode 在严格校验通过后解码到结构体，并拒绝未知字段，
// 避免拼写错误或协议升级被静默忽略。
func Decode(b []byte, v any) error {
	if err := Validate(b, false); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

// Object 在外层文档已校验后，继续强制字段名大小写精确匹配。
func Object(b []byte, allowed, required []string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("expected object")
	}
	names := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		names[name] = true
	}
	for name := range fields {
		if !names[name] {
			return nil, fmt.Errorf("unknown field")
		}
	}
	for _, name := range required {
		if _, ok := fields[name]; !ok {
			return nil, fmt.Errorf("missing field")
		}
	}
	return fields, nil
}
