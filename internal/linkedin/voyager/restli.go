package voyager

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type restliBuffer struct {
	builder strings.Builder
}

func (b *restliBuffer) grow() {
	b.builder.Grow(256)
}

func (b *restliBuffer) writeByte(c byte) {
	b.builder.WriteByte(c)
}

func (b *restliBuffer) writeString(value string) {
	b.builder.WriteString(value)
}

func (b *restliBuffer) String() string {
	return b.builder.String()
}

func (b *restliBuffer) writeInt(value int64) {
	var scratch [20]byte
	encoded := strconv.AppendInt(scratch[:0], value, 10)
	b.writeString(string(encoded))
}

func (b *restliBuffer) writeUint(value uint64) {
	var scratch [20]byte
	encoded := strconv.AppendUint(scratch[:0], value, 10)
	b.writeString(string(encoded))
}

func (b *restliBuffer) writeBool(value bool) {
	if value {
		b.writeString("true")
	} else {
		b.writeString("false")
	}
}

type restliEncoder interface {
	encodeRestLI(*restliBuffer)
}

type searchVariables struct {
	keywords        string
	locationGeoURN  string
	includeLocation bool
	count           int
	start           int
	includeJobState bool
	remoteOnly      bool
	sortBy          string
	spellCorrection bool
}

func (v *searchVariables) encodeRestLI(out *restliBuffer) {
	out.writeString("(count:")
	out.writeInt(int64(v.count))
	out.writeString(",includeJobState:")
	out.writeBool(v.includeJobState)
	out.writeString(",query:(keywords:")
	encodeRestliString(out, v.keywords)
	if v.includeLocation {
		out.writeString(",locationUnion:(geoUrn:")
		encodeRestliString(out, v.locationGeoURN)
		out.writeByte(')')
	}
	out.writeString(",origin:JOB_SEARCH_PAGE_SEARCH_BUTTON,spellCorrectionEnabled:")
	out.writeBool(v.spellCorrection)
	out.writeByte(')')
	if v.sortBy != "" {
		out.writeString(",sortBy:List(")
		encodeRestliString(out, v.sortBy)
		out.writeByte(')')
	}
	out.writeString(",start:")
	out.writeInt(int64(v.start))
	if v.remoteOnly {
		out.writeString(",workplaceType:List(2)")
	}
	out.writeByte(')')
}

type detailVariables struct {
	jobPostingURN   string
	includeJobState bool
}

func (v *detailVariables) encodeRestLI(out *restliBuffer) {
	out.writeString("(cardSectionTypes:List(TOP_CARD_V2,JOB_DESCRIPTION_CARD),includeJobState:")
	out.writeBool(v.includeJobState)
	out.writeString(",jobPostingUrn:")
	encodeRestliString(out, v.jobPostingURN)
	out.writeByte(')')
}

type easyApplyVariables struct {
	jobPostingURN string
}

func (v *easyApplyVariables) encodeRestLI(out *restliBuffer) {
	out.writeString("(jobPostingUrn:")
	encodeRestliString(out, v.jobPostingURN)
	out.writeByte(')')
}

func EncodeVariables(v any) (string, error) {
	var out restliBuffer
	out.grow()
	if err := encodeRestliValue(&out, v); err != nil {
		return "", err
	}
	return out.String(), nil
}

func encodeRestliValue(out *restliBuffer, value any) error {
	switch v := value.(type) {
	case nil:
		out.writeString("null")
	case restliEncoder:
		v.encodeRestLI(out)
	case string:
		encodeRestliString(out, v)
	case bool:
		out.writeBool(v)
	case int:
		out.writeInt(int64(v))
	case int8:
		out.writeInt(int64(v))
	case int16:
		out.writeInt(int64(v))
	case int32:
		out.writeInt(int64(v))
	case int64:
		out.writeInt(v)
	case uint:
		out.writeUint(uint64(v))
	case uint8:
		out.writeUint(uint64(v))
	case uint16:
		out.writeUint(uint64(v))
	case uint32:
		out.writeUint(uint64(v))
	case uint64:
		out.writeUint(v)
	case float32:
		out.writeString(strconv.FormatFloat(float64(v), 'g', -1, 64))
	case float64:
		out.writeString(strconv.FormatFloat(v, 'g', -1, 64))
	case []string:
		encodeRestliStringList(out, v)
	case []any:
		out.writeString("List(")
		for i, item := range v {
			if i > 0 {
				out.writeByte(',')
			}
			if err := encodeRestliValue(out, item); err != nil {
				return err
			}
		}
		out.writeByte(')')
	case map[string]any:
		return encodeRestliMap(out, v)
	default:
		return encodeRestliReflect(out, reflect.ValueOf(value))
	}
	return nil
}

func searchVariablesFromMap(m map[string]any) (searchVariables, bool) {
	if len(m) < 4 || len(m) > 6 {
		return searchVariables{}, false
	}
	count, ok := m["count"].(int)
	if !ok {
		return searchVariables{}, false
	}
	includeJobState, ok := m["includeJobState"].(bool)
	if !ok {
		return searchVariables{}, false
	}
	start, ok := m["start"].(int)
	if !ok {
		return searchVariables{}, false
	}
	query, ok := m["query"].(map[string]any)
	if !ok || len(query) < 3 || len(query) > 4 {
		return searchVariables{}, false
	}
	keywords, ok := query["keywords"].(string)
	if !ok {
		return searchVariables{}, false
	}
	origin, ok := query["origin"].(string)
	if !ok || origin != "JOB_SEARCH_PAGE_SEARCH_BUTTON" {
		return searchVariables{}, false
	}
	spellCorrection, ok := query["spellCorrectionEnabled"].(bool)
	if !ok {
		return searchVariables{}, false
	}
	variables := searchVariables{
		keywords: keywords, count: count, start: start,
		includeJobState: includeJobState, spellCorrection: spellCorrection,
	}
	if len(query) == 4 {
		locationUnion, ok := query["locationUnion"].(map[string]any)
		if !ok || len(locationUnion) != 1 {
			return searchVariables{}, false
		}
		geoURN, ok := locationUnion["geoUrn"].(string)
		if !ok {
			return searchVariables{}, false
		}
		variables.locationGeoURN = geoURN
		variables.includeLocation = true
	}
	for key, value := range m {
		switch key {
		case "count", "includeJobState", "query", "start":
		case "workplaceType":
			list, ok := value.([]string)
			if !ok || len(list) != 1 || list[0] != "2" {
				return searchVariables{}, false
			}
			variables.remoteOnly = true
		case "sortBy":
			list, ok := value.([]string)
			if !ok || len(list) != 1 {
				return searchVariables{}, false
			}
			variables.sortBy = list[0]
		default:
			return searchVariables{}, false
		}
	}
	return variables, true
}

type restliMapPair struct {
	key   string
	value any
}

func encodeRestliMap(out *restliBuffer, m map[string]any) error {
	if variables, ok := searchVariablesFromMap(m); ok {
		variables.encodeRestLI(out)
		return nil
	}
	if len(m) <= 16 {
		var pairs [16]restliMapPair
		count := 0
		for key, value := range m {
			pairs[count] = restliMapPair{key: key, value: value}
			count++
		}
		for i := 1; i < count; i++ {
			for j := i; j > 0 && pairs[j].key < pairs[j-1].key; j-- {
				pairs[j], pairs[j-1] = pairs[j-1], pairs[j]
			}
		}
		return encodeRestliMapPairs(out, pairs[:count])
	}
	pairs := make([]restliMapPair, 0, len(m))
	for key, value := range m {
		pairs = append(pairs, restliMapPair{key: key, value: value})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].key < pairs[j].key })
	return encodeRestliMapPairs(out, pairs)
}

func encodeRestliMapPairs(out *restliBuffer, pairs []restliMapPair) error {
	out.writeByte('(')
	for i, pair := range pairs {
		if i > 0 {
			out.writeByte(',')
		}
		out.writeString(pair.key)
		out.writeByte(':')
		if err := encodeRestliValue(out, pair.value); err != nil {
			return err
		}
	}
	out.writeByte(')')
	return nil
}

func encodeRestliStringList(out *restliBuffer, values []string) {
	out.writeString("List(")
	for i, value := range values {
		if i > 0 {
			out.writeByte(',')
		}
		encodeRestliString(out, value)
	}
	out.writeByte(')')
}

func encodeRestliString(out *restliBuffer, value string) {
	if value == "" {
		out.writeString("''")
		return
	}
	start := 0
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			continue
		}
		if i > start {
			out.writeString(value[start:i])
		}
		out.writeByte('%')
		out.writeByte(upperHex[c>>4])
		out.writeByte(upperHex[c&15])
		start = i + 1
	}
	if start < len(value) {
		out.writeString(value[start:])
	}
}

const upperHex = "0123456789ABCDEF"

func encodeRestliReflect(out *restliBuffer, v reflect.Value) error {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			out.writeString("null")
			return nil
		}
		v = v.Elem()
	}
	if !v.IsValid() {
		out.writeString("null")
		return nil
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		out.writeString("List(")
		for i := 0; i < v.Len(); i++ {
			if i > 0 {
				out.writeByte(',')
			}
			if err := encodeRestliReflectOrValue(out, v.Index(i)); err != nil {
				return err
			}
		}
		out.writeByte(')')
	case reflect.Map:
		keys := v.MapKeys()
		pairs := make([]reflectKeyValue, 0, len(keys))
		for _, key := range keys {
			pairs = append(pairs, reflectKeyValue{key: fmt.Sprint(key.Interface()), value: v.MapIndex(key)})
		}
		sort.Slice(pairs, func(i, j int) bool { return pairs[i].key < pairs[j].key })
		out.writeByte('(')
		for i, pair := range pairs {
			if i > 0 {
				out.writeByte(',')
			}
			out.writeString(pair.key)
			out.writeByte(':')
			if err := encodeRestliReflectOrValue(out, pair.value); err != nil {
				return err
			}
		}
		out.writeByte(')')
	default:
		if v.CanInterface() {
			return encodeRestliValue(out, v.Interface())
		}
		return fmt.Errorf("unsupported Rest.li type %s", v.Type())
	}
	return nil
}

type reflectKeyValue struct {
	key   string
	value reflect.Value
}

func encodeRestliReflectOrValue(out *restliBuffer, value reflect.Value) error {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			out.writeString("null")
			return nil
		}
		value = value.Elem()
	}
	if value.IsValid() && value.CanInterface() {
		switch value.Kind() {
		case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
			return encodeRestliValue(out, value.Interface())
		}
	}
	return encodeRestliReflect(out, value)
}
