// Package local is a bundled, offline embedder: Model2Vec static token
// embeddings (minishlab/potion-base-8M, MIT) compiled into the binary.
// Text is WordPiece-tokenised, token vectors are averaged and L2-normalised —
// no network, no CGO, no external model file.
package local

import (
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
)

// ModelName identifies this embedder in the embeddings table.
const ModelName = "local/potion-base-8M"

//go:embed assets/model.bin
var modelData []byte

//go:embed assets/vocab.txt
var vocabData []byte

const (
	magic      = "SPEM2"
	headerSize = 5 + 2 + 4
)

// Local is the bundled embedding model. Load it once with Default.
type Local struct {
	once  sync.Once
	err   error
	dim   int
	ids   map[string]int32
	scale []float32 // per-token scale for the int8 matrix
	data  []byte    // vocabSize * dim int8 values
	unk   int32
}

var defaultModel = &Local{}

// Default returns the shared, lazily loaded bundled embedder.
func Default() *Local { return defaultModel }

// Model implements embed.Embedder.
func (l *Local) Model() string { return ModelName }

func (l *Local) load() error {
	l.once.Do(func() {
		l.err = l.init()
	})
	return l.err
}

func (l *Local) init() error {
	if len(modelData) < headerSize || string(modelData[:5]) != magic {
		return errors.New("local embeddings: bad model header")
	}
	dim := int(binary.LittleEndian.Uint16(modelData[5:7]))
	vocabSize := int(binary.LittleEndian.Uint32(modelData[7:11]))
	if dim <= 0 || vocabSize <= 0 {
		return fmt.Errorf("local embeddings: bad model shape %dx%d", vocabSize, dim)
	}
	scalesEnd := headerSize + vocabSize*4
	dataEnd := scalesEnd + vocabSize*dim
	if len(modelData) < dataEnd {
		return errors.New("local embeddings: truncated model data")
	}
	scale := make([]float32, vocabSize)
	for i := 0; i < vocabSize; i++ {
		scale[i] = math.Float32frombits(binary.LittleEndian.Uint32(modelData[headerSize+i*4:]))
	}
	lines := strings.Split(strings.TrimRight(string(vocabData), "\n"), "\n")
	if len(lines) < vocabSize {
		return fmt.Errorf("local embeddings: vocab has %d entries, want at least %d", len(lines), vocabSize)
	}
	ids := make(map[string]int32, vocabSize)
	for i, tok := range lines {
		tok = strings.TrimRight(tok, "\r")
		if i < vocabSize {
			ids[tok] = int32(i)
		}
	}
	unk, ok := ids["[UNK]"]
	if !ok {
		return errors.New("local embeddings: vocab has no [UNK]")
	}
	l.dim = dim
	l.ids = ids
	l.scale = scale
	l.data = modelData[scalesEnd:dataEnd]
	l.unk = unk
	return nil
}

// Embed implements embed.Embedder: one L2-normalised vector per text. Empty
// (or token-free) text yields the zero vector.
func (l *Local) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if err := l.load(); err != nil {
		return nil, err
	}
	out := make([][]float32, len(texts))
	for i, text := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out[i] = l.embedOne(text)
	}
	return out, nil
}

func (l *Local) embedOne(text string) []float32 {
	vec := make([]float32, l.dim)
	ids := l.tokenize(text)
	if len(ids) == 0 {
		return vec
	}
	for _, id := range ids {
		off := int(id) * l.dim
		sc := l.scale[id]
		for j := 0; j < l.dim; j++ {
			vec[j] += float32(int8(l.data[off+j])) * sc
		}
	}
	inv := 1 / float32(len(ids))
	var normSq float64
	for j := range vec {
		vec[j] *= inv
		normSq += float64(vec[j]) * float64(vec[j])
	}
	if normSq > 0 {
		f := float32(1 / math.Sqrt(normSq))
		for j := range vec {
			vec[j] *= f
		}
	}
	return vec
}
