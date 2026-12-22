// Command maketable makes the table of the check for random letters,
// ../triples.bin, from the texts that sources.txt names. It downloads them,
// refuses one whose checksum is another, and writes the same table each time to
// its standard output.
// Run it with go generate ./internal/screen/internal/score.
package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/barancezayirli/formward/internal/screen/internal/score"
)

const (
	commonVoice = "https://raw.githubusercontent.com/common-voice/common-voice/2dc538396eb26b6d36160e7db1f09ce0c77332b7/server/data/"
	udhr        = "https://raw.githubusercontent.com/unicode-org/udhr/e6a1b6f8cb048fba115d6b81bab47875a4eca0d8/data/udhr/"

	// none stands for the locale and the checksum of a language Common Voice
	// has no file of.
	none = "-"

	// largestSource is more than the largest text is, several times over.
	largestSource = 16 << 20
)

//go:embed sources.txt
var sourceList string

// source is one file of one language's text.
type source struct{ url, sum string }

// language is the two texts of a language: Common Voice's, which not every
// language has, and the Declaration.
type language struct{ sentences, declaration source }

func languages(list string) ([]language, error) {
	var all []language
	for _, line := range strings.Split(strings.TrimSpace(list), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 4 {
			return nil, fmt.Errorf("sources.txt: %q: want a locale, a checksum, a key and a checksum", line)
		}
		l := language{declaration: source{udhr + "udhr_" + f[2] + ".xml", f[3]}}
		if f[0] != none {
			l.sentences = source{commonVoice + f[0] + "/sentence-collector.txt", f[1]}
		}
		all = append(all, l)
	}
	return all, nil
}

// fetch downloads a source and holds it to its checksum.
func fetch(client *http.Client, s source) (body []byte, err error) {
	res, err := client.Get(s.url)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", s.url, res.Status)
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, largestSource))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", s.url, err)
	}
	if sum := sha256.Sum256(body); hex.EncodeToString(sum[:]) != s.sum {
		return nil, fmt.Errorf("%s: checksum is %x, want %s", s.url, sum, s.sum)
	}
	return body, nil
}

// declarationText is what the XML of a Declaration says in its language: all
// its text but the notes about the translation.
func declarationText(raw []byte) (string, error) {
	var text strings.Builder
	d := xml.NewDecoder(bytes.NewReader(raw))
	notes := 0
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return text.String(), nil
		}
		if err != nil {
			return "", fmt.Errorf("read the XML: %w", err)
		}
		switch t := t.(type) {
		case xml.StartElement:
			if t.Name.Local == "note" {
				notes++
			}
		case xml.EndElement:
			if t.Name.Local == "note" {
				notes--
			}
		case xml.CharData:
			if notes == 0 {
				text.Write(t)
				text.WriteByte('\n')
			}
		}
	}
}

// countWords adds the words of text to words, as the check reads letters. A
// word ends at anything that is no letter and is not passed over.
func countWords(words map[string]int, text string) {
	var word []byte
	end := func() {
		if len(word) > 1 {
			words[string(word)]++
		}
		word = word[:0]
	}
	for _, r := range text {
		switch {
		case score.IsPassedOver(r):
		case unicode.IsLetter(r):
			before := len(word)
			if word = score.AppendLetters(word, r); len(word) == before {
				end() // a letter the table has no place for
			}
		default:
			end()
		}
	}
	end()
}

// triples holds a number for every triple: the first letter or the start of a
// word, a letter, then a letter or the end.
type triples [27][26][27]float64

// Every product below that is added to is wrapped in float64(), which keeps a
// processor from rounding the two as one, so that the table is the same on all.

const (
	// enough is how much counting a language's text needs to count in full.
	enough = 60000
	// backOff is how much a pair of letters seen before few others leans on
	// what follows its second letter alone.
	backOff = 10.0
	unseen  = 2e-5
)

// add puts one language into sum: the share of each triple among all its
// words', each word counted 1 + ln(times it stands there), so that "the" does
// not outweigh the rest. Every language weighs the same, a small text less.
func (sum *triples) add(words map[string]int) {
	sorted := make([]string, 0, len(words))
	for w := range words {
		sorted = append(sorted, w)
	}
	slices.Sort(sorted)

	var counts triples
	total := 0.0
	for _, w := range sorted {
		weight := 1 + math.Log(float64(words[w]))
		a := 0
		for i := range len(w) {
			b, c := int(w[i]-'a'), 26
			if i+1 < len(w) {
				c = int(w[i+1] - 'a')
			}
			counts[a][b][c] += weight
			total += weight
			a = b + 1
		}
	}
	if total == 0 {
		return
	}
	trust := min(1, total/enough)
	for a := range counts {
		for b := range counts[a] {
			for c, n := range counts[a][b] {
				sum[a][b][c] += float64(n / total * trust)
			}
		}
	}
}

// table is how likely each letter is after two others, against one drawn from
// 27 at random, packed as score reads it. A triple seen rarely or never is
// filled in from the pair it ends with, and that from the last letter alone.
func (p *triples) table() ([]byte, error) {
	var (
		pairs, endings     [27][27]float64 // sums over the third letter of [a][b], over the first of [b][c]
		pairKinds          [27][26]int
		alone, afterLetter [27]float64
		letterKinds        [26]int
		all                float64
	)
	for a := range p {
		for b := range p[a] {
			for c, v := range p[a][b] {
				if v > 0 {
					pairKinds[a][b]++
				}
				pairs[a][b] += v
				endings[b][c] += v
			}
		}
	}
	for b := range 26 {
		for c := range 27 {
			if endings[b][c] > 0 {
				letterKinds[b]++
			}
			afterLetter[b] += endings[b][c]
			alone[c] += endings[b][c]
			all += endings[b][c]
		}
	}

	out := make([]byte, score.TripleBytes)
	for a := range p {
		for b := range p[a] {
			for c := range p[a][b] {
				p1 := float64(alone[c]/all*0.9) + 0.1/27
				k := float64(backOff * float64(letterKinds[b]) * unseen * 10)
				p2 := (endings[b][c] + float64(k*p1)) / (afterLetter[b] + k)
				k = float64(backOff*float64(pairKinds[a][b])*unseen) + 1e-7
				v := math.Log((p[a][b][c] + float64(k*p2)) / (pairs[a][b] + k) * 27)
				if math.IsNaN(v) {
					return nil, fmt.Errorf("no number for the triple %d %d %d: too little text", a, b, c)
				}
				level := byte(max(0, min(score.TripleLevels-1, math.Round((v-score.TripleLowest)/score.TripleStep))))
				out[score.TripleIndex(a, b, c)] = level
			}
		}
	}
	return out, nil
}

// build makes the table of the languages, asking get for each of their files.
func build(all []language, get func(source) ([]byte, error)) ([]byte, error) {
	var sum triples
	for _, l := range all {
		var sentences []byte
		if l.sentences.url != "" {
			var err error
			if sentences, err = get(l.sentences); err != nil {
				return nil, err
			}
		}
		raw, err := get(l.declaration)
		if err != nil {
			return nil, err
		}
		declaration, err := declarationText(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l.declaration.url, err)
		}
		words := map[string]int{}
		countWords(words, string(sentences))
		countWords(words, declaration)
		sum.add(words)
	}
	return sum.table()
}

func main() {
	log.SetFlags(0)
	all, err := languages(sourceList)
	if err != nil {
		log.Fatal(err)
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	table, err := build(all, func(s source) ([]byte, error) { return fetch(client, s) })
	if err != nil {
		log.Fatal(err)
	}
	if _, err := os.Stdout.Write(table); err != nil {
		log.Fatalf("write the table: %v", err)
	}
}
