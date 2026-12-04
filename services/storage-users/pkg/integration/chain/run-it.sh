#!/usr/bin/env bash
# Pruebas de integración IT-GSuM (gateway -> storage-users -> MinIO), Entrega 2, equipo C.
#
# Un comando por suite: construye las imágenes si faltan, crea el entorno
# efímero (testcontainers), ejecuta y da un veredicto por caso (IT-GSuM-xx).
#
#   run-it.sh                      # Paso 1 y Paso 2
#   run-it.sh paso1                # solo Paso 1 (gateway + storage-users, MinIO como stub)
#   run-it.sh paso2                # solo Paso 2 (con MinIO real y Toxiproxy)
#   run-it.sh IT-GSuM-11           # un caso concreto (su paso se deduce del número)
#   run-it.sh 11                   # lo mismo, solo con el número
#   run-it.sh 03 11 14             # varios casos
#   run-it.sh IT-GSuM-11/16MiB+1   # un subcaso
#   run-it.sh --list               # lista los casos con su descripción
#   run-it.sh images               # solo construir las imágenes
#   run-it.sh rebuild              # reconstruir la imagen bajo prueba (tras cambiar el código)
#
# Variables opcionales:
#   OC_IT_IMAGE            imagen bajo prueba (por defecto opencloudeu/opencloud:dev)
#   OC_IT_MINIO_IMAGE      imagen de MinIO (por defecto opencloud-it/minio:7aac2a2)
#   OC_IT_KEEP_LOGS=1      guardar los logs de los contenedores aunque todo pase
#   OC_IT_RUN='...'        patrón -run de go test, en lugar del de paso1/paso2/all
#
# Funciona con Docker o con Podman sin root: si no hay acceso al socket de
# Docker y existe el de Podman del usuario, lo usa.
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(git -C "$DIR" rev-parse --show-toplevel)"
PKG=./services/storage-users/pkg/integration/chain/
IMAGE="${OC_IT_IMAGE:-opencloudeu/opencloud:dev}"
MINIO_IMAGE="${OC_IT_MINIO_IMAGE:-opencloud-it/minio:7aac2a2}"

# ---- motor de contenedores
if [[ -z "${DOCKER_HOST:-}" ]] && ! docker info >/dev/null 2>&1; then
  sock="/run/user/$(id -u)/podman/podman.sock"
  if command -v podman >/dev/null 2>&1; then
    [[ -S "$sock" ]] || systemctl --user start podman.socket 2>/dev/null || true
    if [[ -S "$sock" ]]; then
      export DOCKER_HOST="unix://$sock"
    fi
  fi
fi
if [[ "${DOCKER_HOST:-}" == *podman* ]]; then
  ENGINE=podman
  # Ryuk necesita el socket de Docker; con Podman sin root la limpieza la hace la propia prueba.
  export TESTCONTAINERS_RYUK_DISABLED="${TESTCONTAINERS_RYUK_DISABLED:-true}"
else
  ENGINE=docker
fi

has_image() { $ENGINE image inspect "$1" >/dev/null 2>&1; }

build_image_under_test() {
  echo "== construyendo $IMAGE desde $ROOT (opencloud/docker/Dockerfile.multiarch, como make -C opencloud dev-docker)"
  (cd "$ROOT" && $ENGINE build -f opencloud/docker/Dockerfile.multiarch -t "$IMAGE" .)
}

build_minio() {
  echo "== construyendo $MINIO_IMAGE desde el código oficial de MinIO (testdata/minio/Dockerfile)"
  $ENGINE build -t "$MINIO_IMAGE" "$DIR/testdata/minio"
}

ensure_images() {
  has_image "$IMAGE" || build_image_under_test
  has_image "$MINIO_IMAGE" || build_minio
}

# run PATTERN...: one go test per -run pattern (each creates its own environment),
# all into one log, and one verdict at the end.
run() {
  local log rc=0 filter
  log="$DIR/evidence/go-test-$(date +%Y%m%d-%H%M%S).log"
  : >"$log"
  cd "$ROOT"
  set +e
  for filter in "$@"; do
    echo "== go test -run '$filter'" | tee -a "$log"
    go test -tags integration -count=1 -v -timeout 60m -run "$filter" "$PKG" 2>&1 | tee -a "$log"
    [[ ${PIPESTATUS[0]} -eq 0 ]] || rc=1
  done
  set -e
  echo
  echo "== veredicto por caso (salida completa en $log)"
  grep -E '^\s*--- (PASS|FAIL|SKIP): TestPaso[12]/IT-GSuM-[0-9]+ ' "$log" \
    | sed -E 's/^.*--- (PASS|FAIL|SKIP): TestPaso[12]\/(IT-GSuM-[0-9]+) .*/\2  \1/' | sort
  local pass fail
  pass=$(grep -cE '^\s*--- PASS: TestPaso[12]/IT-GSuM-[0-9]+ ' "$log" || true)
  fail=$(grep -cE '^\s*--- FAIL: TestPaso[12]/IT-GSuM-[0-9]+ ' "$log" || true)
  if grep -qE '^--- FAIL: TestPaso[12] ' "$log" && [[ $((pass + fail)) -eq 0 ]]; then
    echo "   el entorno no arrancó: ningún caso se ejecutó (ver $log)"
  fi
  echo "== $pass pasan, $fail fallan"
  return "$rc"
}

usage() {
  cat <<USO
uso: $0 [all|paso1|paso2|images|rebuild|--list]
     $0 CASO...        CASO: IT-GSuM-NN, NN o IT-GSuM-NN/subcaso (p. ej. 11, IT-GSuM-03/b, 11/16MiB+1)
USO
}

# --list: each case with the description its first t.Log prints.
list_cases() {
  local f
  for f in "$DIR/paso1_test.go" "$DIR/paso2_test.go"; do
    echo "== $(basename "$f" _test.go)"
    grep -A1 -E 't\.Run\("IT-GSuM-[0-9]+"' "$f" \
      | sed -nE '/t\.Run/{s/.*"(IT-GSuM-[0-9]+)".*/\1/;h};/t\.Log/{s/.*t\.Log\("(.*)"\).*/\1/;H;x;s/\n/  /p}'
  done
}

# Escapes the regexp metacharacters of a subtest name (go test matches with regexps).
re_quote() { sed -E 's/[][\.^$*+?(){}|]/\\&/g' <<<"$1"; }

# Turns case IDs into go test -run patterns. Whole cases of one step share one
# pattern (one environment); every subcase gets its own pattern.
case_patterns() {
  local arg num sub step p1=() p2=() pats=()
  for arg in "$@"; do
    if [[ ! "$arg" =~ ^([Ii][Tt]-[Gg][Ss][Uu][Mm]-)?([0-9]{1,2})(/(.+))?$ ]]; then
      echo "caso no válido: '$arg'" >&2; usage >&2; exit 2
    fi
    num=$((10#${BASH_REMATCH[2]}))
    sub="${BASH_REMATCH[4]}"
    if ((num >= 1 && num <= 6)); then step=TestPaso1
    elif ((num >= 7 && num <= 20)); then step=TestPaso2
    else echo "no existe el caso IT-GSuM-$(printf %02d "$num") (van del 01 al 20)" >&2; exit 2
    fi
    local id; id=$(printf 'IT-GSuM-%02d' "$num")
    if [[ -n "$sub" ]]; then
      pats+=("^$step\$/^$id\$/^$(re_quote "$sub")\$")
    elif [[ $step == TestPaso1 ]]; then p1+=("$id")
    else p2+=("$id")
    fi
  done
  local IFS='|'
  local out=()
  ((${#p1[@]})) && out+=("^TestPaso1\$/^(${p1[*]})\$")
  ((${#p2[@]})) && out+=("^TestPaso2\$/^(${p2[*]})\$")
  printf '%s\n' "${out[@]}" "${pats[@]}"
}

mkdir -p "$DIR/evidence"
case "${1:-all}" in
  images)  ensure_images ;;
  rebuild) build_image_under_test ;;
  paso1)   ensure_images; run "${OC_IT_RUN:-TestPaso1}" ;;
  paso2)   ensure_images; run "${OC_IT_RUN:-TestPaso2}" ;;
  all)     ensure_images; run "${OC_IT_RUN:-TestPaso1|TestPaso2}" ;;
  -l|--list) list_cases ;;
  -h|--help) usage ;;
  *)
    mapfile -t patterns < <(case_patterns "$@") || exit 2
    ((${#patterns[@]})) || exit 2
    ensure_images
    run "${patterns[@]}"
    ;;
esac
