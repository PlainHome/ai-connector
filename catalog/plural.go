package catalog

// Plural categories, by the CLDR rules, for the languages of the program. The
// wizard uses Intl.PluralRules for the same job in the browser; the table
// below is the Go side (the i18n tool, the tests and the size formatting), and
// both are tested against the same known counts.
//
// A text with a count has one key per category the language needs:
// <key>.one, <key>.few, <key>.many, <key>.other (and .zero, .two for a
// language that has them). English and Danish need only one and other.

// PluralCategories are all the categories, in the order CLDR lists them.
var PluralCategories = []string{"zero", "one", "two", "few", "many", "other"}

// pluralForms lists the categories each language needs for whole numbers.
// "other" is always needed. French, Italian, Portuguese and Spanish also have
// "many", but only for whole millions ("1 million of"): no text here counts
// that high, so those languages give one and other and a million falls back
// to other.
var pluralForms = map[string][]string{
	"en": {"one", "other"},
	"da": {"one", "other"},
	"de": {"one", "other"},
	"nl": {"one", "other"},
	"sv": {"one", "other"},
	"nb": {"one", "other"},
	"no": {"one", "other"},
	"el": {"one", "other"},
	"it": {"one", "other"},
	"es": {"one", "other"},
	"fr": {"one", "other"},
	"pt": {"one", "other"},
	"pl": {"one", "few", "many", "other"},
	"uk": {"one", "few", "many", "other"},
	"zh": {"other"},
}

// PluralForms returns the categories lang needs. An unknown language gets
// one and other.
func PluralForms(lang string) []string {
	if f, ok := pluralForms[baseLang(lang)]; ok {
		return append([]string(nil), f...)
	}
	return []string{"one", "other"}
}

func baseLang(lang string) string {
	for i := 0; i < len(lang); i++ {
		if lang[i] == '-' || lang[i] == '_' {
			return lang[:i]
		}
	}
	return lang
}

// PluralCategory returns the CLDR category of the whole number n in lang.
func PluralCategory(lang string, n int) string {
	if n < 0 {
		n = -n
	}
	switch baseLang(lang) {
	case "pl":
		switch {
		case n == 1:
			return "one"
		case n%10 >= 2 && n%10 <= 4 && !(n%100 >= 12 && n%100 <= 14):
			return "few"
		default:
			return "many"
		}
	case "uk":
		switch {
		case n%10 == 1 && n%100 != 11:
			return "one"
		case n%10 >= 2 && n%10 <= 4 && !(n%100 >= 12 && n%100 <= 14):
			return "few"
		default:
			return "many"
		}
	case "fr", "pt":
		switch {
		case n == 0 || n == 1:
			return "one"
		case n != 0 && n%1000000 == 0:
			return "many"
		}
		return "other"
	case "it", "es":
		switch {
		case n == 1:
			return "one"
		case n != 0 && n%1000000 == 0:
			return "many"
		}
		return "other"
	case "zh":
		return "other"
	default: // en, da, de, nl, sv, nb, el and unknown languages
		if n == 1 {
			return "one"
		}
		return "other"
	}
}

// PluralKey returns the key of the form of base that lang uses for n.
func PluralKey(lang, base string, n int) string { return base + "." + PluralCategory(lang, n) }

// pluralSuffix reports whether key ends in one of the category suffixes and,
// if so, returns the base and the category.
func pluralSuffix(key string) (base, cat string, ok bool) {
	for _, c := range PluralCategories {
		suf := "." + c
		if len(key) > len(suf) && key[len(key)-len(suf):] == suf {
			return key[:len(key)-len(suf)], c, true
		}
	}
	return "", "", false
}
