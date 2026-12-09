package spec

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
)

func SchemaDiff(want, got any) ([]string, error) {
	w, err := normalize(want)
	if err != nil {
		return nil, err
	}
	g, err := normalize(got)
	if err != nil {
		return nil, err
	}
	var out []string
	diffValue("", w, g, &out)
	return out, nil
}

func normalize(v any) (any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	return out, json.Unmarshal(data, &out)
}

func diffValue(path string, want, got any, out *[]string) {
	wm, wok := want.(map[string]any)
	gm, gok := got.(map[string]any)
	if wok && gok {
		keys := make([]string, 0, len(wm)+len(gm))
		for k := range wm {
			keys = append(keys, k)
		}
		for k := range gm {
			if _, ok := wm[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			wv, inW := wm[k]
			gv, inG := gm[k]
			p := join(path, k)
			switch {
			case !inG:
				*out = append(*out, p+": removed")
			case !inW:
				*out = append(*out, p+": added")
			case k == "required":
				diffValue(p, sortedStrings(wv), sortedStrings(gv), out)
			default:
				diffValue(p, wv, gv, out)
			}
		}
		return
	}
	if !reflect.DeepEqual(want, got) {
		*out = append(*out, fmt.Sprintf("%s: was %s, now %s", orRoot(path), compact(want), compact(got)))
	}
}

func sortedStrings(v any) any {
	items, ok := v.([]any)
	if !ok {
		return v
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return v
		}
		names = append(names, s)
	}
	sort.Strings(names)
	out := make([]any, len(names))
	for i, s := range names {
		out[i] = s
	}
	return out
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func orRoot(path string) string {
	if path == "" {
		return "schema"
	}
	return path
}

func compact(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}
