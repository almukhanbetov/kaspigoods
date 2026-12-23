#!/usr/bin/env bash
# Скачивает Google Product Taxonomy (ru-RU, en-US) в data/raw/google_taxonomy/ и пишет SHA256SUMS.
# Источник публичный, без авторизации: https://support.google.com/merchants/answer/6324436
# Условия повторного использования вне Google Merchant Center на странице не указаны — см. docs/CLASSIFIER_SOURCES.md.
set -euo pipefail
cd "$(dirname "$0")/.."
dir=data/raw/google_taxonomy
mkdir -p "$dir"
for loc in ru-RU en-US; do
  f="$dir/taxonomy-with-ids.$loc.txt"
  curl -fsS --retry 3 -m 120 -o "$f.tmp" "https://www.google.com/basepages/producttype/taxonomy-with-ids.$loc.txt"
  head -1 "$f.tmp" | grep -q '^# Google_Product_Taxonomy_Version:' || { echo "unexpected content in $f.tmp" >&2; exit 1; }
  mv "$f.tmp" "$f"
done
(cd "$dir" && sha256sum taxonomy-with-ids.*.txt > SHA256SUMS && cat SHA256SUMS)
head -1 "$dir/taxonomy-with-ids.en-US.txt"
