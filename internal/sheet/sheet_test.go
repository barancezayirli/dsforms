package sheet

import "testing"

// TestCSVSafe is F1-R1: what is written as text, and what stays as typed.
func TestCSVSafe(t *testing.T) {
	t.Parallel()
	for name, cases := range map[string]map[string]string{
		"at the start": {
			"=danger": "'=danger", "+danger": "'+danger", "-danger": "'-danger", "@danger": "'@danger",
			"\tdanger": "'\tdanger", "\rdanger": "'\rdanger",
			"＝one": "'＝one", "＋one": "'＋one", "－one": "'－one", "＠one": "'＠one",
			"+44 20 7946 0958": "'+44 20 7946 0958",
			"- item":           "'- item",
		},
		"after a semicolon, a tab or a line break": {
			"a;=b": "a;'=b", "a;+b": "a;'+b", "a;-b": "a;'-b", "a;@b": "a;'@b",
			"a\t=b": "a\t'=b", "a\n=b": "a\n'=b", "a\r=b": "a\r'=b", "a\r\n=b": "a\r\n'=b",
			"a;＝b": "a;'＝b", "a;＋b": "a;'＋b", "a;－b": "a;'－b", "a;＠b": "a;'＠b",
			"a;  =b": "a;  '=b", "a\n =b": "a\n '=b",
			"a;-5": "a;'-5", "a;－5": "a;'－5", "a\n-élan": "a\n'-élan", "a\t-A1": "a\t'-A1",
			"a;- 5": "a;'- 5", "a;-- 5": "a;'-- 5", "a\n- item": "a\n'- item", "a\n-- Ada": "a\n'-- Ada", "a\n－ item": "a\n'－ item",
			"sorry;-(": "sorry;'-(", "a;-( 1+1)": "a;'-( 1+1)", "a; －(1+1)": "a; '－(1+1)", "a;-+1": "a;'-+1", "a;-,": "a;'-,",
			"a;-": "a;'-", "a\n--\nAda": "a\n'--\nAda", "a\n-- \r\nAda": "a\n'-- \r\nAda", "a\n－－\nb": "a\n'－－\nb",
			"a;-;b": "a;'-;b", "a; - - ;b": "a; '- - ;b", "a\t-\tb": "a\t'-\tb", "a;-\tb": "a;'-\tb", "a\t-;b": "a\t'-;b",
			// A double quote hides nothing.
			`a;"=1+1;b`: `a;"'=1+1;b`, `a;" =1+1`: `a;" '=1+1`, `a; ""+b`: `a; ""'+b`, "a\t\"@b": "a\t\"'@b", "a\n\"＝b": "a\n\"'＝b",
			`a;"-5"`: `a;"'-5"`, `a;-";b`: `a;'-";b`,
			";=b":             ";'=b",
			"a;=b;c;\n+d\t@e": "a;'=b;c;\n'+d\t'@e",
			"=a;=b":           "'=a;'=b",
			"\xff;=b":         "\xff;'=b",
			"Hello,\n\nPlease send:\n- two chairs\n- one table; blue\n\nCall me:\n+44 20 7946 0958\nAda": "Hello,\n\nPlease send:\n'- two chairs\n'- one table; blue\n\nCall me:\n'+44 20 7946 0958\nAda",
		},
		"as typed": {
			"": "", " ": "", "safe": "", "a=b": "", "a = b": "", "1+1": "", "a - b": "", "ada@example.com": "",
			"ada@example.com; bob@example.com": "",
			"020 7946-0958":                    "",
			"(+44) 20 7946 0958":               "",
			"Thanks ;-) see you":               "", "a;-)": "", "a;-), b": "", "a;-)))": "", "a;－) b": "", `a;"-)`: "",
			`She said "yes"; "no" - and left`: "", `a;"b"`: "", `a;"";b`: "",
			"https://example.com/list;page=2?sort=-date;q=a+b&to=@ada": "",
			"Élodie Müller; naïve café – déjà vu":                      "",
			"👍🏽 great; 🙂 thanks\n👩‍👩‍👧 = family":                       "",
			"'=quoted": "", "a;'=quoted": "", "a;b": "", "a;\n;": "", "\xff;\xfe": "",
		},
	} {
		for in, want := range cases {
			if name == "as typed" {
				want = in
			}
			if got := csvSafe(in); got != want {
				t.Errorf("F1-R1 %s: csvSafe(%q) = %q, want %q", name, in, got, want)
			}
		}
	}
}
