#!/bin/sh
# Installs Arya's voice (Kokoro, Apache 2.0) into this folder. About 350 MB of
# model, plus Python packages. Delete voice/.venv and voice/model to remove it.
set -e
cd "$(dirname "$0")"
command -v uv >/dev/null || { echo "Install uv first: brew install uv"; exit 1; }
[ -x .venv/bin/python ] || uv venv --quiet --python 3.12 .venv
uv pip install --quiet --python .venv/bin/python "kokoro-onnx==0.6.1"
mkdir -p model
from=https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.0
for f in kokoro-v1.0.onnx voices-v1.0.bin; do
  [ -f "model/$f" ] || { curl -fL --retry 3 -s -o "model/$f.part" "$from/$f" && mv "model/$f.part" "model/$f"; }
done
[ ! -f model.sha256 ] || shasum -a 256 -c model.sha256
echo "Arya's voice is ready."
