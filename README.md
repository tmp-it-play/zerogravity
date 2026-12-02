# zerogravity (`zgy`)

Claude Code CLI 스타일의 풀스크린(Alt-Screen) 커스텀 TUI 클라이언트입니다.
Go + Bubble Tea 기반으로 구현되었으며, 백엔드로 `agy acp`(Agent Client Protocol stdio JSON-RPC 서버)를 연동하여 Antigravity 인증, 모델, 도구, MCP, 권한 요청, 취소, 스트리밍 기능을 그대로 활용합니다.

## Architecture

```text
zerogravity/
├── cmd/zgy/           # CLI 진입점, 플래그 파싱, Git 브랜치 감지, 프로세스 정리
├── internal/
│   ├── acp/           # agy acp stdio JSON-RPC 2.0 클라이언트 (session/new, list, resume 포함)
│   ├── config/        # 전역 + 프로젝트(.zgy/config.toml) 설정 로드/저장
│   ├── router/        # Role -> 모델/Effort/페일오버 체인 매트릭스
│   └── tui/           # Bubble Tea v2 풀스크린 TUI (콕핏, 피커, 텔레메트리, 입력창)
└── go.mod
```

## Build & Run

사전 요구사항:
- Go 1.24+
- 로그인 완료된 `agy` CLI (`agy acp` 실행 가능 상태)

```powershell
# 전역 설치 (GOPATH/bin이 PATH에 포함되어 있으면 어디서든 zgy 실행 가능)
go install ./cmd/zgy
zgy

# 또는 로컬 빌드 후 실행
go build -o zgy.exe ./cmd/zgy
.\zgy.exe

# 또는 빌드 없이 바로 실행
go run ./cmd/zgy
```

옵션:
- `--cwd <path>`: ACP 세션 작업 디렉터리 지정 (기본값: 현재 디렉터리)
- `--agy <path>`: `agy` 실행 파일 경로 지정 (기본값: `agy`)
- `--dangerously-skip-permissions`: `agy acp --dangerously-skip-permissions` 전달
- `--sandbox`: `agy acp --sandbox` 전달
- `--theme <name>`: 색상 테마 지정 (`/theme`로 저장한 값보다 우선)
- `--version`: 버전 출력

## Themes

배경색을 칠하지 않는 미니멀 디자인이라 터미널 자체 배경 위에 그대로 얹힙니다 (Diff 밴드만 예외).

- `auto` (기본): 본문은 터미널 기본 글자색, 강조색은 흰/검 배경 모두에서 읽히는 중간 명도
- `paper`: 흰 배경 터미널용
- `ink`: 어두운 배경 터미널용
- `ember`: 따뜻한 톤, 라이트/다크 공용

`/theme`으로 바꾼 값은 `%AppData%\zgy\config.toml` (macOS/Linux는 OS 설정 디렉터리의 `zgy/config.toml`)에 저장됩니다.
Windows에서는 터미널 배경색을 감지할 수 없어 자동 라이트/다크 전환 대신 양쪽에서 읽히는 `auto` 팔레트를 씁니다.

## Harness

`zgy`는 `agy acp` 위에서 동작하는 하네스로, 토큰과 지연 시간을 줄이는 쪽을 우선합니다.

- **Fast path**: 일반 프롬프트는 추가 LLM 호출 없이 현재 세션 하나로 바로 전송합니다. `system_prompt_append`는 세션을 시작할 때 고정 프리픽스로 한 번만 주입해 프롬프트 캐시가 깨지지 않게 합니다.
- **Roles** (`/roles`, `/role <name>`):
  - `scout`: `gemini-4-carbon` low, fallback `gemini-4-hydrogen` low
  - `builder`: `claude-opus-5-5` medium, fallback `claude-sonnet-5-5` high
  - `planner`: `gemini-4-neon` high, fallback `claude-opus-5-5` high
  - `verifier`: builder와 반대 계열로 자동 배정 (builder가 `claude-*`면 `gemini-4-neon` high, `gemini-*`면 `claude-opus-5-5` medium)
  - 체인 중 `agy`가 제공하지 않는 모델은 건너뛰고, 거부된 모델은 다음 모델로 넘어갑니다. `/roles` 모달의 `Left`/`Right` Effort 조정은 이번 적용에만 쓰이고 저장되지 않습니다.
- **Telemetry**:
  - 턴 푸터 예: `end_turn | 1.2s (TTFT 0.4s) | 13.5k tok | cache 84%`
  - `/usage`: 세션 누적 input/output/thought/cached read, 캐시 히트율, 컨텍스트 사용량, 평균 TTFT
  - `agy`의 `inputTokens`에는 캐시 읽기가 들어 있지 않으므로, 캐시 히트율은 `cached / (input + cached)`로 계산합니다.
- **Context watchdog**: 컨텍스트 사용률이 60% 이상이면 상태줄에 주의 색상과 `/compact`(agy가 제공할 때) 권장을, 80% 이상이면 경고 색상과 `/compact or /clear` 안내를 표시합니다. 80%를 넘는 순간 대화에도 한 번 안내합니다.
- **Sessions** (`/sessions`, `/resume [id-prefix]`): 시작할 때 백그라운드로 `session/list`를 불러와 현재 워크스페이스 세션만 최신순으로 보여줍니다. 경로는 URL 인코딩과 한글 경로를 정규화해 비교합니다. `/resume`은 `session/resume`으로 세션을 바꿉니다. 에이전트 쪽 기록은 유지되지만 이전 메시지를 화면에 다시 그리지는 않습니다.

설정 (전역 `%AppData%\zgy\config.toml` 위에 `<workspace>/.zgy/config.toml`이 덮어씀):

```toml
theme = "paper"
role.scout.model = "gemini-4-carbon"
role.scout.effort = "low"
role.scout.fallback = "gemini-4-hydrogen:low, gemini-4-neon:low"
role.verifier.model = "auto"
system_prompt_append = "Answer in Korean. Prefer minimal diffs."
```

## Commands & Keybindings

슬래시 커맨드 (`/`를 입력하면 내장 커맨드와 에이전트 제공 커맨드를 함께 보여주는 팔레트가 열립니다):
- `/help`: 명령어 및 단축키 안내
- `/clear`: 대화 기록 초기화 및 새 ACP 세션 시작
- `/roles`, `/role <name>`: Role 매트릭스 모달 / 즉시 전환
- `/usage`: 세션 토큰, 캐시, 컨텍스트, TTFT
- `/sessions`, `/resume [id-prefix]`: 워크스페이스 최근 세션 선택 / ID 앞자리로 재개
- `/mode [id]`: 실행 모드 변경 또는 선택 모달 열기 (`default`, `accept-edits`, `auto`, `plan`)
- `/model [id]`: 모델 피커 열기. `Up`/`Down`(`j`/`k`)으로 베이스 모델, `Left`/`Right`(`h`/`l`, `-`/`+`)로 Effort 선택, `Enter` 적용. 인자는 베이스 ID(`gemini-4-carbon`, 현재 Effort 유지)와 전체 ID(`gemini-4-carbon-low`) 모두 허용. Effort가 없는 모델(Orchestrator 계열)은 `n/a`
- `/effort [level]` (별칭 `/think`): 현재 모델의 Effort 변경 또는 선택 모달 열기 (모델이 지원하는 레벨만 허용)
- `/theme [name]`: 테마 변경 또는 선택 모달 열기 (`auto`, `paper`, `ink`, `ember`)
- `/quit` (`/exit`): 안전한 종료 (`agy acp` 자식 프로세스 정리)
- `!<command>`: 에이전트를 거치지 않고 작업 디렉터리에서 셸 명령 실행 (Windows는 PowerShell, 2분 타임아웃)

주요 단축키:
- `Enter`: 메시지 전송 / 슬래시 커맨드 실행
- `Ctrl+J` / `Alt+Enter`: 입력창 줄바꿈
- `Up` / `Down`: 입력 히스토리 탐색 (팔레트가 열려 있으면 항목 선택)
- `Tab`: 팔레트에서 선택한 커맨드 자동 완성
- `Ctrl+T`: Thinking 블록 접기/펼치기
- `Ctrl+O`: Diff 밴드와 긴 셸 출력 접기/펼치기
- `PgUp` / `PgDown` / 마우스 휠: 대화 뷰포트 스크롤
- `Esc`: 스트리밍 응답 즉시 취소 (`session/cancel`) 또는 모달/팔레트 닫기
- `Esc Esc`: 마지막 턴 되감기 (확인 후 화면에서 제거하고 프롬프트를 입력창에 복원. 에이전트 컨텍스트는 되돌려지지 않으므로 완전 초기화는 `/clear`)
- `Ctrl+C`: 스트리밍 취소 / 입력 초기화 / 종료
- 권한 요청 모달 활성 시: `Up`/`Down` + `Enter`, `1`~`9`, `y`(한 번 허용), `a`(항상 허용), `n`(거부), `Esc`(취소)

## Testing

```powershell
# 단위 테스트
go test ./...

# 실제 agy acp 라이브 연동 테스트
$env:ZGY_LIVE_ACP="1"; go test -v -run TestLiveAgyACP ./internal/acp
```
