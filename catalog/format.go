package catalog

import (
	"strconv"
	"strings"
)

// sizeStyle is how a language writes a size: the decimal mark, the space before the unit, and the
// unit names for bytes, kB, MB, GB and TB. It is modelled on what the browser's Intl.NumberFormat
// writes for a short byte unit, because the wizard formats sizes with Intl in the page's language,
// and a size must read the same in a message from the program and on the page. wizard/src/bytes.test.ts
// and catalog/i18n_test.go check the same rows.
type sizeStyle struct {
	mark  string
	space string
	units [5]string
}

var (
	siPlain = [5]string{"B", "kB", "MB", "GB", "TB"}
	sizes   = map[string]sizeStyle{
		"en": {".", " ", [5]string{"byte", "kB", "MB", "GB", "TB"}},
		"da": {",", " ", siPlain},
		"de": {",", " ", [5]string{"Byte", "kB", "MB", "GB", "TB"}},
		"nl": {",", " ", [5]string{"byte", "kB", "MB", "GB", "TB"}},
		"fr": {",", " ", [5]string{"o", "ko", "Mo", "Go", "To"}},
		"es": {",", " ", siPlain},
		"it": {",", " ", [5]string{"byte", "kB", "MB", "GB", "TB"}},
		"pt": {",", " ", [5]string{"bytes", "kB", "MB", "GB", "TB"}},
		"pl": {",", " ", siPlain},
		"uk": {",", " ", [5]string{"Б", "кБ", "МБ", "ГБ", "ТБ"}},
		"sv": {",", " ", siPlain},
		"nb": {",", " ", siPlain},
		"no": {",", " ", siPlain},
		"el": {",", " ", [5]string{"byte", "kB", "MB", "GB", "TB"}},
		"zh": {".", " ", siPlain},
	}
)

func styleFor(lang string) sizeStyle {
	if s, ok := sizes[baseLang(lang)]; ok {
		return s
	}
	return sizes["en"]
}

// DecimalSeparator is the character between whole and fractional digits in lang.
func DecimalSeparator(lang string) string { return styleFor(lang).mark }

// FormatSize writes n bytes in SI units (1 kB = 1000 bytes) with one decimal for kB and above, in
// the way the language writes it: "994.5 MB" in English, "994,5 MB" in Danish, German or Polish,
// "994,5 Mo" in French (with a narrow no-break space), "994,5 МБ" in Ukrainian.
func FormatSize(n int64, lang string) string {
	st := styleFor(lang)
	if n < 1000 {
		return strconv.FormatInt(n, 10) + st.space + st.units[0]
	}
	f := float64(n)
	for i := 1; i < 5; i++ {
		f /= 1000
		if f < 1000 || i == 4 {
			s := strconv.FormatFloat(f, 'f', 1, 64)
			return strings.Replace(s, ".", st.mark, 1) + st.space + st.units[i]
		}
	}
	return ""
}
