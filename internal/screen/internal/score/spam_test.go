package score

import "testing"

func TestScore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data map[string]string
		want int
	}{
		{
			name: "ham no links",
			data: map[string]string{"name": "Jane Doe", "message": "Hello, I loved your work."},
			want: 0,
		},
		{
			name: "ham one link",
			data: map[string]string{"message": "See https://example.com for details"},
			want: 0,
		},
		{
			name: "two links scores per link past first",
			data: map[string]string{"message": "https://a.com and https://b.com"},
			want: 2,
		},
		{
			name: "scheme plus www counts as one link",
			data: map[string]string{"message": "visit https://www.example.com"},
			want: 0,
		},
		{
			name: "bbcode markup link alone is instant drop",
			data: map[string]string{"message": "[url=http://x.com]click[/url]"},
			want: 6,
		},
		{
			name: "html anchor markup alone is instant drop",
			data: map[string]string{"message": "<a href=\"http://x.com\">click</a>"},
			want: 6,
		},
		{
			name: "bare bbcode url marker is instant drop",
			data: map[string]string{"message": "[url]http://x.com[/url]"},
			want: 6,
		},
		{
			name: "bbcode link marker is instant drop",
			data: map[string]string{"message": "[link]http://x.com[/link]"},
			want: 6,
		},
		{
			name: "single keyword",
			data: map[string]string{"message": "buy backlinks now"},
			want: 5,
		},
		{
			name: "bare forex no longer matches (substring narrowed)",
			data: map[string]string{"message": "we offer the best forex deals around"},
			want: 0,
		},
		{
			name: "forex trading keyword matches",
			data: map[string]string{"message": "join our forex trading group"},
			want: 5,
		},
		{
			name: "forex signals keyword matches",
			data: map[string]string{"message": "daily forex signals here"},
			want: 5,
		},
		{
			name: "multi-word keyword",
			data: map[string]string{"message": "buy seo service packages"},
			want: 5,
		},
		{
			name: "unsubscribe keyword",
			data: map[string]string{"message": "click here to unsubscribe"},
			want: 5,
		},
		{
			name: "two keywords",
			data: map[string]string{"message": "casino and viagra deals"},
			want: 10,
		},
		{
			name: "three links plus keyword",
			data: map[string]string{"message": "casino http://a.com http://b.com http://c.com"},
			want: 9,
		},
		{
			name: "url in name field",
			data: map[string]string{"name": "http://spam.com", "message": "hi"},
			want: 4,
		},
		{
			name: "case insensitive keyword",
			data: map[string]string{"message": "Cheap BACKLINKS"},
			want: 5,
		},
		{
			name: "markup link plus extra plain link",
			data: map[string]string{"message": "[url=http://x.com]hi[/url] also http://y.com"},
			want: 8,
		},
		{
			name: "url in mixed-case name field",
			data: map[string]string{"Name": "http://spam.com", "message": "hi"},
			want: 4,
		},
		{
			name: "single gibberish field alone kept (pile-up only)",
			data: map[string]string{"company": "Gfngfxr Consulting"},
			want: 3,
		},
		{
			name: "surname hard to say is no gibberish",
			data: map[string]string{"company": "Sobczyk Consulting"},
			want: 0,
		},
		{
			name: "two gibberish fields pile up to drop threshold",
			data: map[string]string{"message": "AvAJQuWVbvzQPBGpngyOW", "name": "Gfngfxr Viqymx"},
			want: 6,
		},
		{
			name: "short tokens exempt from gibberish check",
			data: map[string]string{"company": "IBM LLC"},
			want: 0,
		},
		{
			name: "vowel-light real brand name not flagged",
			data: map[string]string{"company": "Dropbox"},
			want: 0,
		},
		{
			name: "url and gibberish in same field detected (token-scoped exemption)",
			data: map[string]string{"message": "visit http://spam.com Gfngfxr"},
			want: 3,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Score(tt.data); got != tt.want {
				t.Errorf("Score() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestIsSpam(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data map[string]string
		want bool
	}{
		{
			name: "below threshold (single keyword, score 5) kept",
			data: map[string]string{"message": "buy backlinks now"},
			want: false,
		},
		{
			name: "genuine unsubscribe request alone kept",
			data: map[string]string{"message": "Please unsubscribe me from your newsletter"},
			want: false,
		},
		{
			name: "url in name field alone (score 4) kept",
			data: map[string]string{"name": "http://spam.com", "message": "hi"},
			want: false,
		},
		{
			name: "markup link alone dropped",
			data: map[string]string{"message": "<a href=\"http://x.com\">hi</a>"},
			want: true,
		},
		{
			name: "four links at threshold dropped",
			data: map[string]string{"message": "http://a.com http://b.com http://c.com http://d.com"},
			want: true,
		},
		{
			name: "two keywords well over threshold dropped",
			data: map[string]string{"message": "casino and viagra deals"},
			want: true,
		},
		{
			name: "clean message kept",
			data: map[string]string{"name": "Jane", "message": "Loved the talk, thanks!"},
			want: false,
		},
		{
			name: "single gibberish field alone kept",
			data: map[string]string{"company": "Gfngfxr Consulting"},
			want: false,
		},
		{
			name: "two gibberish fields at threshold dropped",
			data: map[string]string{"message": "AvAJQuWVbvzQPBGpngyOW", "name": "Gfngfxr Viqymx"},
			want: true,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := IsSpam(tt.data); got != tt.want {
				t.Errorf("IsSpam() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestRealFalsePositiveSubmissions pins the filter against realistic *legitimate*
// submissions that the gibberish heuristic used to drop — the mirror image of
// TestRealSpamSamples. Two independent bugs produced these drops: accented Latin
// vowels counted as letters but not as vowels (so any accented word looked
// vowel-starved), and correlated fields (name/company vs. their own email
// address) double-counting one underlying string as two independent signals.
// Every row must stay strictly below the drop threshold.
func TestRealFalsePositiveSubmissions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		data      map[string]string
		wantScore int
	}{
		{
			name: "polish enquiry with accented vowels",
			data: map[string]string{
				"name":    "Wojciech Szczęsny",
				"message": "Dzień dobry, proszę o wycenę.",
			},
			wantScore: 0,
		},
		{
			name: "turkish enquiry with dotless i and umlauts",
			data: map[string]string{
				"name":    "Şükrü Yılmaz",
				"company": "Yılmaz Tekstil",
				"message": "Merhaba, bir teklif almak istiyorum.",
			},
			wantScore: 0,
		},
		{
			name: "vietnamese enquiry with stacked diacritics",
			data: map[string]string{
				"name":    "Nguyễn Thị Hương",
				"message": "Xin chào, tôi muốn hỏi giá.",
			},
			wantScore: 0,
		},
		{
			name: "surname-derived email must not double-count the surname",
			data: map[string]string{
				"name":    "Mateusz Sobczyk",
				"email":   "m.sobczyk@sobczyk.pl",
				"message": "Hi, I'd like a quote.",
			},
			wantScore: 0,
		},
		{
			name: "company-derived email must not double-count a company name without vowels",
			data: map[string]string{
				"name":    "Jan Novak",
				"company": "Gfngfxr",
				"email":   "hr@gfngfxr.co",
			},
			wantScore: gibberishWeight,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Score(tt.data); got != tt.wantScore {
				t.Errorf("Score() = %d, want %d", got, tt.wantScore)
			}
			if IsSpam(tt.data) {
				t.Errorf("IsSpam() = true, want false (real submission must be kept)")
			}
		})
	}
}

// TestRealSpamSamples pins the filter against spam actually captured in
// production. Each must be dropped; these are the regression guard for the
// 2026-06-25 retune (see the design doc revision). The originals scored
// 7/4/5 on the pre-retune filter — two of three slipped through.
//
// wantScore is the least a sample scores. Two of them hold a random string that
// the check for random letters once missed ("gzlrm…", "Ecthogb"): finding it is
// right and adds its points, so those points alone may be more. The points of
// every other check are exact.
func TestRealSpamSamples(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		data       map[string]string
		wantScore  int
		wantOthers int
	}{
		{
			name:      "automisto24 html anchor plus repeated url",
			data:      map[string]string{"message": "Here to explore discussions, exchange ideas, and gain fresh perspectives throughout the journey. I like learning from different perspectives and contributing whenever I can. Here is my site-<a href=\"https://automisto24.com.ua/\">AutoMisto24</a> https://automisto24.com.ua/ sample"},
			wantScore: 8, wantOthers: 8,
		},
		{
			name:      "jayrn marketersmentor three links plus unsubscribe",
			data:      map[string]string{"message": "Hi, it’s Jayrn. Watch it here: https://marketersmentor.com/referral-system.php?refer=openapps.pro To multiplying your leverage, Jayrn My Blog: https://www.jayrn.com Unsubscribe: https://marketersmentor.com/unsubscribe.php?d=openapps.pro gzlrmkmdswesheytngrwediuoipqzm"},
			wantScore: 9, wantOthers: 9,
		},
		{
			name:      "russian proctology single html anchor punycode",
			data:      map[string]string{"message": "Проктологическое заболевание — это повсеместная патология. <a href=\"https://xn----etbhrcdtbbfidklik5p.xn--p1ai/service/hemorrhoid/\">удаление геморроя цена в москве</a> Ранняя помощь даёт возможность."},
			wantScore: 6, wantOthers: 6,
		},
		{
			name: "gibberish-fill bot: random name/message, plausible-looking company/email",
			data: map[string]string{
				"company":      "Ecthogb LLC",
				"email":        "t.u.kilo.v.i.n.2.46@gmail.com",
				"inquiry_type": "Stack Audit",
				"message":      "AvAJQuWVbvzQPBGpngyOW",
				"name":         "Gfngfxr Viqymx",
				"saas_spend":   "Under $1,000/mo",
			},
			wantScore: 6,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, signals := Detail(tt.data)
			if got < tt.wantScore {
				t.Errorf("Detail() score = %d, want at least %d", got, tt.wantScore)
			}
			others := 0
			for _, s := range signals {
				if s.Check != CheckGibberish {
					others += s.Weight
				}
			}
			if others != tt.wantOthers {
				t.Errorf("the checks other than gibberish give %d, want %d: %+v", others, tt.wantOthers, signals)
			}
			if !IsSpam(tt.data) {
				t.Errorf("IsSpam() = false, want true (real spam must be dropped)")
			}
		})
	}
}

// TestSQLInjectionProbesDropped pins the filter against real sqlmap-style
// injection probes captured against a live form's public submission endpoint.
// The app is not actually SQL-injectable (all queries are parameterized and
// submitted data is stored as one JSON blob), but the probes are pure noise
// that a human operator should never see in their inbox — each is a
// near-zero false-positive bot signature, so it instant-drops like markup.
func TestSQLInjectionProbesDropped(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data map[string]string
	}{
		{
			name: "extractvalue error-based blind probe",
			data: map[string]string{"message": "' AND EXTRACTVALUE(2794,CONCAT(0x7e,((SELECT (ELT(2794=2794,1)))),0x7e))-- -"},
		},
		{
			name: "order by column-count probe",
			data: map[string]string{"email": "' ORDER BY 1-- -"},
		},
		{
			name: "union select probe",
			data: map[string]string{"message": "1' AND 1=1 UNION SELECT NULL-- -"},
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if !IsSpam(tt.data) {
				t.Errorf("IsSpam() = false, want true (SQL injection probe must be dropped)")
			}
		})
	}
}
