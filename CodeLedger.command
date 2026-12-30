#!/bin/bash
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
# Required Notice: Copyright Techinshit (https://github.com/Techinshit)
#
# CodeLedger GUI launcher for macOS.
# Double-click this file in Finder to open the CodeLedger browser GUI.
cd "$(dirname "$0")" || exit 1

if [ ! -x "./codeledger" ]; then
  echo "codeledger 실행 파일을 찾을 수 없습니다."
  echo "이 파일을 codeledger 실행 파일과 같은 폴더에 두세요: $(pwd)"
else
  ./codeledger gui "$@"
  status=$?
  if [ "$status" -ne 0 ]; then
    echo
    echo "CodeLedger GUI가 오류로 종료되었습니다. (종료 코드 $status)"
  fi
fi

echo
read -r -n 1 -s -p "Enter 키를 누르면 이 창을 닫습니다."
echo
