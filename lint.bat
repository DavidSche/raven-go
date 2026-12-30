@echo off
REM ============================================================================
REM raven-go local quality gate (Windows cmd version)
REM
REM Order: gofmt check -> go build -> go vet -> golangci-lint
REM Any failure aborts with non-zero exit code (blocks commit/push).
REM
REM Usage:
REM   lint.bat          full check
REM   lint.bat --fix    auto-fix fixable issues then full check
REM
REM Note: for /r only matches *.go; .git contains no .go files,
REM       so no findstr exclusion is needed.
REM ============================================================================
setlocal
cd /d "%~dp0"

set "FIX_MODE=0"
if "%1"=="--fix" set "FIX_MODE=1"

echo ==^> [1/4] gofmt
if "%FIX_MODE%"=="1" (
  for /r %%f in (*.go) do gofmt -w "%%f"
  echo     gofmt -w done
) else (
  set "DIRTY="
  for /f "delims=" %%f in ('gofmt -l . 2^>nul') do (
    set "DIRTY=1"
  )
  if defined DIRTY (
    echo     [X] some files failed gofmt, run lint.bat --fix to auto-format
    exit /b 1
  )
  echo     clean
)

echo ==^> [2/4] go build ./...
go build ./...
if errorlevel 1 exit /b 1

echo ==^> [3/4] go vet ./...
go vet ./...
if errorlevel 1 exit /b 1

echo ==^> [4/4] golangci-lint run ./...
where golangci-lint >nul 2>nul
if errorlevel 1 (
  echo     [X] golangci-lint not found. Install: go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
  exit /b 1
)
if "%FIX_MODE%"=="1" (
  golangci-lint run --fix ./...
) else (
  golangci-lint run ./...
)
if errorlevel 1 exit /b 1

echo.
echo [OK] all passed: gofmt / go build / go vet / golangci-lint
