#!/usr/bin/env bash
# setup-embedder.sh — provision everything the LOCAL MiniLM embedder
# build needs on a fresh machine/VM, with the version pins and the
# reasons for them. Written Dec 18, 2026 (Robert's "ATLAS FIX IF
# CAN" board) after the original setup existed only as prose in
# EXTRACTION.md and binaries under one VM's ~/workspace/tools/.
#
# Layout produced (all under $TOOLS, default ~/workspace/tools):
#   go/                                  Go toolchain
#   onnxruntime-linux-x64-1.24.1/        ONNX Runtime shared lib
#   tokenizers/libtokenizers.a           static tokenizer lib (link)
#   models/all-MiniLM-L6-v2/             model.onnx + tokenizer.json
#
# PINS AND WHY:
#   Go 1.25.x        — the engine module's go directive. hugot
#                      v0.7.0 (below) is the newest hugot whose own
#                      go directive is <= 1.25; v0.8+ would force a
#                      toolchain bump on the whole engine for one
#                      dependency.
#   hugot v0.7.0     — pinned in backend/go.mod; see above.
#   ONNX Runtime     — yalue/onnxruntime_go v1.27 (hugot v0.7.0's
#     1.24.1           binding) requires ORT API 24. 1.20.1 fails
#                      session init ("API version [24] not
#                      available") — verified live Dec 16, 2026.
#   libtokenizers    — daulet/tokenizers v1.26.0 (hugot v0.7.0's
#     v1.26.0          pin); the .a must match the Go module version
#                      or linking/ABI breaks. Fetched from the
#                      daulet/tokenizers release of the same tag.
#   all-MiniLM-L6-v2 — production parity: the HyperNexus kernel's
#                      embedder (Robert's Dec 16, 2026 ruling (a)).
#                      384-dim. Model files NEVER go in the repo.
#
# After setup, build + run:
#   export PATH=$TOOLS/go/bin:$PATH
#   export CGO_LDFLAGS="-L$TOOLS/tokenizers"
#   cd backend && CGO_ENABLED=1 go build -tags ORT -o atlas-enrich ./cmd/enrich
#   ATLAS_EMBED_MODEL_PATH=$TOOLS/models/all-MiniLM-L6-v2 \
#   ATLAS_ORT_LIB=$TOOLS/onnxruntime-linux-x64-1.24.1/lib \
#   LD_LIBRARY_PATH=$TOOLS/onnxruntime-linux-x64-1.24.1/lib \
#     ./atlas-enrich -db <corpus copy.db> -stage embed -embedder local -limit 5
# NOTE: ATLAS_ORT_LIB takes the lib DIRECTORY (hugot v0.7 option),
# not the .so path.
set -euo pipefail

TOOLS="${ATLAS_TOOLS:-$HOME/workspace/tools}"
GO_VER="${GO_VER:-1.25.0}"
ORT_VER="1.24.1"
TOKENIZERS_VER="v1.26.0"
mkdir -p "$TOOLS/models/all-MiniLM-L6-v2" "$TOOLS/tokenizers"

if [ ! -x "$TOOLS/go/bin/go" ]; then
  echo ">> Go $GO_VER"
  curl -sL "https://go.dev/dl/go${GO_VER}.linux-amd64.tar.gz" | tar --no-same-owner -C "$TOOLS" -xz
fi
if [ ! -f "$TOOLS/onnxruntime-linux-x64-${ORT_VER}/lib/libonnxruntime.so" ]; then
  echo ">> ONNX Runtime $ORT_VER"
  curl -sL "https://github.com/microsoft/onnxruntime/releases/download/v${ORT_VER}/onnxruntime-linux-x64-${ORT_VER}.tgz" | tar --no-same-owner -C "$TOOLS" -xz
fi
if [ ! -f "$TOOLS/tokenizers/libtokenizers.a" ]; then
  echo ">> libtokenizers $TOKENIZERS_VER"
  curl -sL "https://github.com/daulet/tokenizers/releases/download/${TOKENIZERS_VER}/libtokenizers.linux-amd64.tar.gz" | tar --no-same-owner -C "$TOOLS/tokenizers" -xz
fi
MODEL_DIR="$TOOLS/models/all-MiniLM-L6-v2"
if [ ! -f "$MODEL_DIR/model.onnx" ]; then
  echo ">> model.onnx (87 MB)"
  curl -sL -o "$MODEL_DIR/model.onnx" "https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2/resolve/main/onnx/model.onnx"
fi
if [ ! -f "$MODEL_DIR/tokenizer.json" ]; then
  echo ">> tokenizer.json"
  curl -sL -o "$MODEL_DIR/tokenizer.json" "https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2/resolve/main/tokenizer.json"
fi
echo "OK: embedder toolchain under $TOOLS"
"$TOOLS/go/bin/go" version
ls -lh "$MODEL_DIR" "$TOOLS/tokenizers/libtokenizers.a" "$TOOLS/onnxruntime-linux-x64-${ORT_VER}/lib/libonnxruntime.so" | grep -v '^total'
