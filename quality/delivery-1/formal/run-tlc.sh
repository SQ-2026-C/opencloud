#!/usr/bin/env bash
# Ejecuta TLC sobre todas las configuraciones del Modelo A.
# Uso: bash run-tlc.sh [cfg...]   (TLA2TOOLS=/ruta/tla2tools.jar para otro jar)
set -u
cd "$(dirname "$0")"
JAR="${TLA2TOOLS:-$(ls -d ~/.vscode/extensions/tlaplus.vscode-ide-*/tools/tla2tools.jar 2>/dev/null | tail -1)}"
[ -f "$JAR" ] || { echo "No se encontro tla2tools.jar; define TLA2TOOLS"; exit 2; }
mkdir -p results
CFGS=("$@"); [ ${#CFGS[@]} -eq 0 ] && CFGS=(AsIs_*.cfg Fixed_All.cfg)
for cfg in "${CFGS[@]}"; do
  name="${cfg%.cfg}"
  echo "=== $name ==="
  java -XX:+UseParallelGC -cp "$JAR" tlc2.TLC -config "$cfg" -workers auto \
       -metadir "${TMPDIR:-/tmp}/tlc-$name" -cleanup Postprocessing.tla > "results/$name.txt" 2>&1
  grep -E "Model checking completed|is violated|Error:|distinct states found" "results/$name.txt" | head -5
done
