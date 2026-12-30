package queryset

import (
	"fmt"
	"reflect"
	"strings"
)

func isStrList(v any) bool {
	if v == nil {
		return false
	}

	switch reflect.TypeOf(v).Kind() {
	case reflect.Slice:
		slice, ok := v.([]string)
		return ok && slice != nil
	case reflect.Array:
		value := reflect.ValueOf(v)
		if value.Len() > 0 && value.Index(0).Kind() == reflect.String {
			return true
		}
	default:
		return false
	}
	return false
}

// numericKinds is a set of all reflect.Kind values that represent numeric types
var numericKinds = map[reflect.Kind]struct{}{
	reflect.Int:     {},
	reflect.Int8:    {},
	reflect.Int16:   {},
	reflect.Int32:   {},
	reflect.Int64:   {},
	reflect.Uint:    {},
	reflect.Uint8:   {},
	reflect.Uint16:  {},
	reflect.Uint32:  {},
	reflect.Uint64:  {},
	reflect.Float32: {},
	reflect.Float64: {},
}

func isNumericKind(kind reflect.Kind) bool {
	_, ok := numericKinds[kind]
	return ok
}

func isStringKind(kind reflect.Kind) bool {
	return kind == reflect.String
}

func isBoolKind(kind reflect.Kind) bool {
	return kind == reflect.Bool
}

func isListKind(kind reflect.Kind) bool {
	return kind == reflect.Slice || kind == reflect.Array
}

// repeatSQL joins a non-empty list of identical SQL fragments.
func repeatSQL(fragment, separator string, count int) string {
	if count == 1 {
		return fragment
	}
	var sql strings.Builder
	sql.Grow(len(fragment)*count + len(separator)*(count-1))
	sql.WriteString(fragment)
	for i := 1; i < count; i++ {
		sql.WriteString(separator)
		sql.WriteString(fragment)
	}
	return sql.String()
}

func genStrListValueLikeSQL(p *QuerySetImpl, condition *cond, fieldName string, valueOf reflect.Value, notFlag int, operator, valueFormat string) {
	op := p.OperatorSQL(operator, "")

	fragment := fmt.Sprintf(op, fieldName, not[notFlag])
	args := make([]any, valueOf.Len())
	for i := range args {
		if i > 0 && valueOf.Index(i).IsZero() {
			p.SetError(operatorValueEmptyError, operator)
			args = args[:i]
			break
		}
		args[i] = fmt.Sprintf(valueFormat, valueOf.Index(i).Interface())
	}
	separator := " " + conjunctions[notFlag^1] + " "
	condition.SetSQL(repeatSQL(fragment, separator, len(args)), args)
}

func joinSQL(filterSql *strings.Builder, filterArgs *[]any, index int, condition *cond) {
	if filterSql == nil || filterArgs == nil || condition == nil {
		return
	}
	if index != 0 {
		filterSql.WriteByte(' ')
		filterSql.WriteString(condition.Conj)
		filterSql.WriteByte(' ')
	}
	filterSql.WriteString(condition.SQL)
	*filterArgs = append(*filterArgs, condition.Args...)
}

// wrapWithBackticks wraps field name with backticks
func wrapWithBackticks(str string) string {
	if str == "" {
		return str
	}
	// If already wrapped, don't modify (optimized check)
	if len(str) > 1 && str[0] == '`' && str[len(str)-1] == '`' {
		return str
	}
	// Wrap field with backticks
	return "`" + str + "`"
}
