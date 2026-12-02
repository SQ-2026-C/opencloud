#!/usr/bin/env bash
# Adequacy (fault detection): applies each seeded interaction defect, runs the
# suite, reports which tests failed because of it, and reverts the defect.
#
# A test that already fails WITHOUT the defect (a finding of the baseline) is
# not evidence that the defect was detected, so it is subtracted: a defect is
# detected only by tests that pass in the baseline and fail with the defect.
#
#   bash services/proxy/integration/policies/mutants/run-mutants.sh
#
# Requires a clean working tree for the files the patches touch.
set -u

# Work from the repository root whatever the current directory is: git apply
# only touches paths under the directory it runs in.
DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"   # absolute path of mutants/
cd "$(git -C "$DIR" rev-parse --show-toplevel)" || exit 1
SUITE=./services/proxy/integration/policies/

shopt -s nullglob
patches=("$DIR"/*.patch)
if [ ${#patches[@]} -eq 0 ]; then
  echo "no .patch files found in $DIR"
  exit 1
fi

# Names of the tests that fail, one per line, sorted.
failing() {
  go test -count=1 -v "$SUITE" 2>&1 \
    | grep -E '^\s*--- FAIL' \
    | sed -E 's/^\s*--- FAIL: ([^ ]+).*/\1/' \
    | sort -u
}

echo "== baseline (no defect) =="
baseline=$(failing)
if [ -z "$baseline" ]; then
  echo "   no test fails"
else
  echo "   tests that already fail without any defect (not counted as detection):"
  printf '%s\n' "$baseline" | sed 's/^/     /'
fi

for patch in "${patches[@]}"; do
  name=$(basename "$patch" .patch)
  echo
  echo "== $name =="
  if ! git apply "$patch"; then
    echo "   could not apply the patch (is the tree clean?)"
    continue
  fi
  failed=$(failing)
  git apply -R "$patch"

  # only what fails now and did not fail in the baseline
  detected=$(comm -13 <(printf '%s\n' "$baseline") <(printf '%s\n' "$failed"))
  if [ -z "$detected" ]; then
    echo "   NOT DETECTED: no test that passes in the baseline failed"
  else
    echo "   detected by:"
    printf '%s\n' "$detected" | sed 's/^/     /'
  fi
done
