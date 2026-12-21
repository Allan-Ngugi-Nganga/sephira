# Bundled embedding model

`assets/model.bin` and `assets/vocab.txt` are a quantised copy of
[`minishlab/potion-base-8M`](https://huggingface.co/minishlab/potion-base-8M)
(Model2Vec static embeddings, MIT licence; vocabulary via
`BAAI/bge-base-en-v1.5`, MIT). The 29,528 × 256 float32 matrix was quantised
per row to int8 (scale factor per token, stored in the file header) — cosine
similarity is preserved to ~1e-3 — and the WordPiece vocabulary is the original
`vocab.txt`. The embedder reproduces the model's preprocessing in Go
(`internal/embed/local`): lowercase, strip accents, split on punctuation and CJK,
WordPiece, mean of token vectors, L2 normalise.
