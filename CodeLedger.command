#!/bin/bash
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
# Required Notice: Copyright Techinshit (https://github.com/Techinshit)
#
# CodeLedger GUI launcher for macOS.
# Double-click this file in Finder to open the CodeLedger browser GUI.
cd "$(dirname "$0")" || exit 1
DIR="$(pwd)"

pause_and_exit() {
  local code="$1"
  echo
  read -r -n 1 -s -p "Enter 키를 누르면 이 창을 닫습니다."
  echo
  exit "$code"
}

# Browser downloads carry com.apple.quarantine. On macOS, Gatekeeper kills an
# ad-hoc signed / unsigned command-line binary on launch ("Killed: 9",
# exit code 137) even though the launcher script itself can run. Clear the
# quarantine flag for this folder before starting codeledger.
if command -v xattr >/dev/null 2>&1; then
  xattr -dr com.apple.quarantine "$DIR" >/dev/null 2>&1 || true
fi

if [ -f "./codeledger" ] && [ ! -x "./codeledger" ]; then
  chmod +x "./codeledger" 2>/dev/null || true
fi

if [ ! -f "./codeledger" ]; then
  echo "codeledger 실행 파일을 찾을 수 없습니다."
  echo "이 파일을 codeledger 실행 파일과 같은 폴더에 두세요: $DIR"
  pause_and_exit 1
fi

if [ ! -x "./codeledger" ]; then
  echo "codeledger 실행 권한이 없습니다: $DIR/codeledger"
  echo "터미널에서 다음 명령을 실행한 뒤 다시 시도하세요:"
  echo "  chmod +x \"$DIR/codeledger\""
  pause_and_exit 1
fi

host_arch="$(uname -m)"
bin_info="$(file -b "./codeledger" 2>/dev/null || true)"
case "$bin_info" in
  *arm64*)
    if [ "$host_arch" != "arm64" ]; then
      echo "이 실행 파일은 Apple Silicon(arm64)용이지만 현재 Mac은 $host_arch 입니다."
      echo "릴리스에서 macos-amd64 압축 파일을 받아 사용하세요."
      pause_and_exit 1
    fi
    ;;
  *x86_64*)
    if [ "$host_arch" = "arm64" ]; then
      echo "이 실행 파일은 Intel(x86_64)용이지만 현재 Mac은 Apple Silicon(arm64)입니다."
      echo "릴리스에서 macos-arm64 압축 파일을 받아 사용하세요."
      pause_and_exit 1
    fi
    ;;
esac

if [ "${CODELEDGER_NO_PAUSE:-0}" = "1" ]; then
  exec "./codeledger" gui "$@"
fi

./codeledger gui "$@"
status=$?
if [ "$status" -ne 0 ]; then
  echo
  if [ "$status" -eq 137 ] || [ "$status" -eq 9 ]; then
    echo "macOS Gatekeeper가 실행 파일을 차단했습니다. (종료 코드 $status)"
    echo "터미널에서 다음 명령을 실행한 뒤 다시 시도하세요:"
    echo "  xattr -dr com.apple.quarantine \"$DIR\""
  else
    echo "CodeLedger GUI가 오류로 종료되었습니다. (종료 코드 $status)"
  fi
fi

pause_and_exit "$status"
