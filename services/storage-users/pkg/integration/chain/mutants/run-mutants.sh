#!/usr/bin/env bash
# Adecuación (§3.5, diseño §8.2): inyecta un defecto cada vez (DI-1 a DI-7),
# ejecuta la suite IT-GSuM y registra qué casos lo detectan.
#
# Un caso que ya falla SIN defectos (hallazgo de la línea base, p. ej.
# IT-GSuM-06 o IT-GSuM-16) no cuenta como detección: un defecto lo detectan
# solo los casos que pasan en la línea base y fallan con el defecto.
#
#   mutants/run-mutants.sh               # todos los defectos
#   mutants/run-mutants.sh DI-2 DI-4     # solo algunos
#   REUSE_BASELINE=1 mutants/run-mutants.sh DI-4   # sin repetir la línea base
#
# Los defectos en el código de la imagen (todos menos DI-7) se compilan en una
# imagen propia, opencloudeu/opencloud:dev-DI-n, que se borra al terminar: la
# imagen limpia no se toca. DI-7 cambia la regla del registro que el entorno de
# prueba entrega al gateway, así que usa la imagen limpia.
# Requiere un árbol de trabajo limpio en los archivos que tocan los parches.
set -uo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CHAIN="$(dirname "$DIR")"
ROOT="$(git -C "$DIR" rev-parse --show-toplevel)"
PKG=./services/storage-users/pkg/integration/chain/
IMAGE="${OC_IT_IMAGE:-opencloudeu/opencloud:dev}"
OUT="$CHAIN/evidence/mutants"
mkdir -p "$OUT"
cd "$ROOT" || exit 1

# Same engine detection as run-it.sh.
if [[ -z "${DOCKER_HOST:-}" ]] && ! docker info >/dev/null 2>&1; then
  sock="/run/user/$(id -u)/podman/podman.sock"
  [[ -S "$sock" ]] || systemctl --user start podman.socket 2>/dev/null || true
  [[ -S "$sock" ]] && export DOCKER_HOST="unix://$sock"
fi
if [[ "${DOCKER_HOST:-}" == *podman* ]]; then
  ENGINE=podman
  export TESTCONTAINERS_RYUK_DISABLED="${TESTCONTAINERS_RYUK_DISABLED:-true}"
else
  ENGINE=docker
fi

# IDs of the cases that fail, one per line, sorted. If a suite fails before
# running any case (the environment does not start), all of its cases fail.
failing() {
  local image="$1" log="$2"
  OC_IT_IMAGE="$image" go test -tags integration -count=1 -v -timeout 60m "$PKG" >"$log" 2>&1
  failing_from_log "$log"
}

# Compared at the level of the innermost failing (sub)case: IT-GSuM-11/16MiB failing
# under a defect is a detection even if IT-GSuM-11/0B already fails without defects.
failing_from_log() {
  local log="$1" n
  {
    grep -E '^\s*--- FAIL: TestPaso[12]/IT-GSuM-[0-9]+' "$log" \
      | sed -E 's/^\s*--- FAIL: TestPaso[12]\/(IT-GSuM-[^ ]+) .*/\1/' | sort -u \
      | awk 'NR > 1 && index($0, prev "/") != 1 { print prev } { prev = $0 } END { if (NR) print prev }'
    if grep -qE '^--- FAIL: TestPaso1 ' "$log" && ! grep -qE -- '--- (PASS|FAIL): TestPaso1/' "$log"; then
      for n in $(seq 1 6); do printf 'IT-GSuM-%02d\n' "$n"; done
    fi
    if grep -qE '^--- FAIL: TestPaso2 ' "$log" && ! grep -qE -- '--- (PASS|FAIL): TestPaso2/' "$log"; then
      for n in $(seq 7 20); do printf 'IT-GSuM-%02d\n' "$n"; done
    fi
  } | sort -u
}

patches=()
if [[ $# -gt 0 ]]; then
  for id in "$@"; do patches+=("$DIR/$id"-*.patch); done
else
  patches=("$DIR"/DI-*.patch)
fi

echo "== línea base (sin defectos), imagen $IMAGE"
if [[ -n "${REUSE_BASELINE:-}" && -f "$OUT/baseline.log" ]]; then
  echo "   (reutiliza $OUT/baseline.log)"
  baseline=$(failing_from_log "$OUT/baseline.log")
else
  baseline=$(failing "$IMAGE" "$OUT/baseline.log")
fi
if [[ -z "$baseline" ]]; then
  echo "   ningún caso falla"
else
  echo "   casos que ya fallan sin defectos (no cuentan como detección):"
  printf '%s\n' "$baseline" | sed 's/^/     /'
fi

summary=()
for patch in "${patches[@]}"; do
  name=$(basename "$patch" .patch)
  id=${name%%-[a-z]*}
  echo
  echo "== $name"
  if ! git apply "$patch"; then
    echo "   no se pudo aplicar el parche (¿árbol limpio?)"
    summary+=("$id: no aplicado")
    continue
  fi
  image="$IMAGE"
  if git apply --numstat "$patch" | awk '{print $3}' | grep -qv '_test\.go$'; then
    image="${IMAGE%:*}:dev-$id"
    echo "   construyendo $image"
    if ! $ENGINE build -q -f opencloud/docker/Dockerfile.multiarch -t "$image" . >"$OUT/$id-build.log" 2>&1; then
      echo "   la imagen no compila con el defecto (ver $OUT/$id-build.log)"
      git apply -R "$patch"
      summary+=("$id: no compila")
      continue
    fi
  fi
  failed=$(failing "$image" "$OUT/$id.log")
  git apply -R "$patch"
  [[ "$image" != "$IMAGE" ]] && $ENGINE rmi -f "$image" >/dev/null 2>&1

  detected=$(comm -13 <(printf '%s\n' "$baseline") <(printf '%s\n' "$failed") | grep . || true)
  if [[ -z "$detected" ]]; then
    echo "   NO DETECTADO: ningún caso que pasa en la línea base falló"
    summary+=("$id: NO DETECTADO")
  else
    echo "   detectado por:"
    printf '%s\n' "$detected" | sed 's/^/     /'
    summary+=("$id: $(printf '%s ' $detected)")
  fi
done

echo
echo "== resumen (logs en $OUT)"
printf '%s\n' "${summary[@]}" | tee "$OUT/summary.txt"
