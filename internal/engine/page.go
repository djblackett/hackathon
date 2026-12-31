package engine

// MostOnPage is the largest page. A list on a screen asks for the rows it
// shows, not for all.
const MostOnPage = 10_000

// Page is a part of a list.
type Page[T any] struct {
	Total  int `json:"total"`
	Offset int `json:"offset"`
	Items  []T `json:"items"`
}

// Window says which part of a list is wanted.
type Window struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

func (w Window) valid() error {
	if w.Limit < 1 || w.Limit > MostOnPage {
		return SettingError{"limit", "must be 1-10000"}
	}
	if w.Offset < 0 {
		return SettingError{"offset", "must not be negative"}
	}
	return nil
}

// Cut returns the wanted part of a list.
func Cut[T any](all []T, w Window) (Page[T], error) {
	return cutTo(all, w, func(x T) T { return x })
}

// cutTo makes rows only for the part that is wanted.
func cutTo[T, R any](all []T, w Window, row func(T) R) (Page[R], error) {
	if err := w.valid(); err != nil {
		return Page[R]{}, err
	}
	from := min(len(all), w.Offset)
	some := all[from:min(len(all), from+w.Limit)]
	out := Page[R]{Total: len(all), Offset: from, Items: make([]R, len(some))}
	for i, x := range some {
		out.Items[i] = row(x)
	}
	return out, nil
}
