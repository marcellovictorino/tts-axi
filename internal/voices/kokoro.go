package voices

// kokoro lists Kokoro 82M v1.0's English voices graded C or better in the
// model's VOICES.md; the lower grades were trained on minutes of audio or on
// poorly matched text. Names keep Kokoro's own form: the first letter is the
// accent (a American, b British), the second the gender. The engine pins one
// file per name.
var kokoro = []Voice{
	{Name: "af_heart", Lang: "en", Description: "Kokoro, American English, female (grade A)"},
	{Name: "af_bella", Lang: "en", Description: "Kokoro, American English, female (grade A-)"},
	{Name: "af_nicole", Lang: "en", Description: "Kokoro, American English, female, soft (grade B-)"},
	{Name: "af_aoede", Lang: "en", Description: "Kokoro, American English, female (grade C+)"},
	{Name: "af_kore", Lang: "en", Description: "Kokoro, American English, female (grade C+)"},
	{Name: "af_sarah", Lang: "en", Description: "Kokoro, American English, female (grade C+)"},
	{Name: "af_alloy", Lang: "en", Description: "Kokoro, American English, female (grade C)"},
	{Name: "af_nova", Lang: "en", Description: "Kokoro, American English, female (grade C)"},
	{Name: "am_fenrir", Lang: "en", Description: "Kokoro, American English, male (grade C+)"},
	{Name: "am_michael", Lang: "en", Description: "Kokoro, American English, male (grade C+)"},
	{Name: "am_puck", Lang: "en", Description: "Kokoro, American English, male (grade C+)"},
	{Name: "bf_emma", Lang: "en", Description: "Kokoro, British English, female (grade B-)"},
	{Name: "bf_isabella", Lang: "en", Description: "Kokoro, British English, female (grade C)"},
	{Name: "bm_fable", Lang: "en", Description: "Kokoro, British English, male (grade C)"},
	{Name: "bm_george", Lang: "en", Description: "Kokoro, British English, male (grade C)"},
}

func init() {
	for i := range kokoro {
		kokoro[i].model = "kokoro"
	}
}

// Kokoro lists the Kokoro voices. None is ever a default: they speak only
// when named.
func Kokoro() []Voice { return append([]Voice(nil), kokoro...) }
