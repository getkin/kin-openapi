package openapi3gen

import (
	"cmp"
	"reflect"
	"slices"
	"sync"
)

var (
	typeInfos      = map[reflect.Type]*theTypeInfo{}
	typeInfosMutex sync.RWMutex
)

// theTypeInfo contains information about JSON serialization of a type
type theTypeInfo struct {
	Type   reflect.Type
	Fields []theFieldInfo
}

// getTypeInfo returns theTypeInfo for the given type.
func getTypeInfo(t reflect.Type) *theTypeInfo {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	typeInfosMutex.RLock()
	typeInfo, exists := typeInfos[t]
	typeInfosMutex.RUnlock()
	if exists {
		return typeInfo
	}
	if t.Kind() != reflect.Struct {
		typeInfo = &theTypeInfo{
			Type: t,
		}
	} else {
		// Allocate
		typeInfo = &theTypeInfo{
			Type:   t,
			Fields: make([]theFieldInfo, 0, 16),
		}

		// Add fields
		typeInfo.Fields = appendFields(nil, nil, t)

		// Sort fields. The last field with a given name is the one that is kept, so as
		// in encoding/json the least nested one has to come after the ones it shadows.
		slices.SortStableFunc(typeInfo.Fields, func(a, b theFieldInfo) int {
			return cmp.Or(
				cmp.Compare(a.JSONName, b.JSONName),
				cmp.Compare(len(b.Index), len(a.Index)),
			)
		})
	}

	// Publish
	typeInfosMutex.Lock()
	typeInfos[t] = typeInfo
	typeInfosMutex.Unlock()
	return typeInfo
}
