package local

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"testing"
)

type refFile struct {
	Dim   int         `json:"dim"`
	Texts []string    `json:"texts"`
	Ref   [][]float32 `json:"ref"`
}

func dot(a, b []float32) float64 {
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func TestEmbedMatchesReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/ref.json")
	if err != nil {
		t.Fatalf("read ref: %v", err)
	}
	var ref refFile
	if err := json.Unmarshal(raw, &ref); err != nil {
		t.Fatalf("parse ref: %v", err)
	}
	l := Default()
	vecs, err := l.Embed(context.Background(), ref.Texts)
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vecs) != len(ref.Texts) {
		t.Fatalf("got %d vectors for %d texts", len(vecs), len(ref.Texts))
	}
	for i, v := range vecs {
		if len(v) != ref.Dim {
			t.Fatalf("text %d: dim %d want %d", i, len(v), ref.Dim)
		}
		var maxDiff float64
		for j := range v {
			if d := math.Abs(float64(v[j] - ref.Ref[i][j])); d > maxDiff {
				maxDiff = d
			}
		}
		cos := dot(v, ref.Ref[i])
		if maxDiff > 2e-3 || cos < 0.999 {
			t.Fatalf("text %q: maxDiff %.4g cos %.6f (tokens %v)", ref.Texts[i], maxDiff, cos, l.tokenize(ref.Texts[i]))
		}
	}
}

func TestTokenizeMatchesModel(t *testing.T) {
	cases := map[string][]int32{
		"the cat sat on the mat":  {1002, 3943, 1944, 1012, 1002, 12529},
		"Café naïve—don't panic!": nil, // checked for count + unk below
	}
	l := Default()
	for text, want := range cases {
		if want == nil {
			continue
		}
		ids := l.tokenize(text)
		if len(ids) != len(want) {
			t.Fatalf("%q: ids %v want %v", text, ids, want)
		}
		for i := range want {
			if ids[i] != want[i] {
				t.Fatalf("%q: ids %v want %v", text, ids, want)
			}
		}
	}
	// punctuation, accents, CJK and emoji
	if ids := l.tokenize("Café naïve—don't panic!"); len(ids) != 8 {
		t.Fatalf("accent/punct token count = %d, ids=%v", len(ids), ids)
	}
	zh := l.tokenize("中文测试 and emoji 😀")
	if len(zh) != 9 { // 中 文 UNK UNK and em ##oj ##i UNK
		t.Fatalf("mixed token count = %d", len(zh))
	}
	if ids := l.tokenize(""); len(ids) != 0 {
		t.Fatalf("empty text tokens = %v", ids)
	}
}

func TestEmbedIsNormalisedAndSimilar(t *testing.T) {
	l := Default()
	vecs, err := l.Embed(context.Background(), []string{
		"the cat sat on the mat",
		"a kitten is a small cat",
		"quarterly tax filings for the company",
		"",
	})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	for i, v := range vecs[:3] {
		var n float64
		for _, x := range v {
			n += float64(x) * float64(x)
		}
		if math.Abs(math.Sqrt(n)-1) > 1e-4 {
			t.Fatalf("vector %d not unit length: %.5f", i, math.Sqrt(n))
		}
	}
	for _, x := range vecs[3] {
		if x != 0 {
			t.Fatalf("empty text vector not zero")
		}
	}
	catKitten := dot(vecs[0], vecs[1])
	catTax := dot(vecs[0], vecs[2])
	if catKitten < 0.4 {
		t.Fatalf("cat/kitten similarity too low: %.3f", catKitten)
	}
	if catTax > 0.25 {
		t.Fatalf("cat/tax similarity too high: %.3f", catTax)
	}
}

func TestEmptyTextZeroVector(t *testing.T) {
	v, err := Default().Embed(context.Background(), []string{""})
	if err != nil || len(v) != 1 || len(v[0]) != 256 {
		t.Fatalf("Embed empty = %v, err %v", v, err)
	}
	for _, x := range v[0] {
		if x != 0 {
			t.Fatalf("empty text gave non-zero vector")
		}
	}
}
