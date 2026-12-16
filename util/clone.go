package util

import "reflect"

// Clone returns a deep copy of the value source points to: pointers, slices,
// maps and interfaces are copied, so changing the copy never changes the
// source and the other way round. Unexported struct fields are copied
// shallow. Returns nil for nil.
func Clone[T any](source *T) *T {
	if source == nil {
		return nil
	}

	result := new(T)
	deepCopyValue(reflect.ValueOf(result).Elem(), reflect.ValueOf(source).Elem())

	return result
}

func deepCopyValue(dest, source reflect.Value) {
	switch source.Kind() {
	case reflect.Pointer:
		if source.IsNil() {
			return
		}
		value := reflect.New(source.Elem().Type())
		deepCopyValue(value.Elem(), source.Elem())
		dest.Set(value)

	case reflect.Interface:
		if source.IsNil() {
			return
		}
		value := reflect.New(source.Elem().Type()).Elem()
		deepCopyValue(value, source.Elem())
		dest.Set(value)

	case reflect.Slice:
		if source.IsNil() {
			return
		}
		value := reflect.MakeSlice(source.Type(), source.Len(), source.Len())
		for i := 0; i < source.Len(); i++ {
			deepCopyValue(value.Index(i), source.Index(i))
		}
		dest.Set(value)

	case reflect.Array:
		for i := 0; i < source.Len(); i++ {
			deepCopyValue(dest.Index(i), source.Index(i))
		}

	case reflect.Map:
		if source.IsNil() {
			return
		}
		value := reflect.MakeMapWithSize(source.Type(), source.Len())
		iter := source.MapRange()
		for iter.Next() {
			item := reflect.New(iter.Value().Type()).Elem()
			deepCopyValue(item, iter.Value())
			value.SetMapIndex(iter.Key(), item)
		}
		dest.Set(value)

	case reflect.Struct:
		dest.Set(source)
		for i := 0; i < source.NumField(); i++ {
			if !dest.Field(i).CanSet() {
				continue
			}
			deepCopyValue(dest.Field(i), source.Field(i))
		}

	default:
		dest.Set(source)
	}
}
