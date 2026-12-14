# LiteLLM Setup

LiteLLM 가상 키 한 개로 로컬 AI 도구를 설정하는 터미널 앱입니다. 설치된 도구와 기존 Bogyie 설정을 확인하고 앱별로 모델을 선택할 수 있습니다. 서버 주소는 첫 설정에서 입력합니다. Python이나 Go를 설치할 필요가 없습니다.

## 실행

[최신 릴리스](https://github.com/Bogyie/litellm-setup/releases/latest)에서 운영체제와 CPU에 맞는 실행 파일을 받거나 이 저장소의 실행 스크립트를 사용하세요. 스크립트는 CPU를 감지하고 저장소의 `SHA256SUMS`로 릴리스 파일을 확인한 뒤 사용자 캐시에서 실행합니다. 스크립트를 사용할 때는 저장소 전체를 받으세요.

| OS | 실행 스크립트 | 릴리스 파일 |
| --- | --- | --- |
| macOS | `./setup-macos.sh` | `litellm-setup-darwin-arm64` (Apple Silicon), `litellm-setup-darwin-amd64` (Intel) |
| Linux | `./setup-linux.sh` | `litellm-setup-linux-amd64`, `litellm-setup-linux-arm64` |
| Windows | `.\setup-windows.cmd` | `litellm-setup-windows-amd64.exe`, `litellm-setup-windows-arm64.exe` |

macOS와 Linux에서 바이너리만 받았다면 실행 권한을 부여하고 터미널에서 엽니다. 예를 들어 Apple Silicon에서는 다음과 같습니다.

```sh
chmod +x litellm-setup-darwin-arm64
./litellm-setup-darwin-arm64
```

Windows에서는 PowerShell에서 `.\litellm-setup-windows-amd64.exe`처럼 실행합니다. 릴리스 파일은 별도 코드 서명이나 공증을 거치지 않습니다. 원본 저장소와 체크섬을 확인하세요.

## 설정과 수정

1. 방향키로 이동하고 Space로 선택을 바꾼 뒤 Enter로 진행합니다. Ctrl+C로 적용 전에 취소할 수 있습니다. PATH와 표준 설치 위치에서 발견한 앱을 표시합니다. 앱 자체를 설치하지는 않습니다.
2. 직접 신뢰하는 LiteLLM HTTPS 주소와 가상 키를 입력합니다. 주소 끝의 `/v1`은 생략할 수 있습니다. 로컬 테스트는 루프백 HTTP도 허용합니다. 키는 입력 중 숨겨지며 모델 조회 시 다른 주소로 리디렉션되지 않습니다.
3. 서버의 `GET /v1/models` 응답에서 사용할 모델을 고릅니다. 여러 앱에 공통 목록을 적용하거나 각각 다르게 구성할 수 있습니다. 기존 설정을 수정하려면 같은 명령을 다시 실행합니다.
   Pi, Codex, OpenCode를 선택하면 모델에 등록할 컨텍스트 창을 한 번 고릅니다. Enter를 누르면 기본 1,000,000토큰을 사용합니다. 512K, 256K, 128K, 64K도 선택할 수 있으며 기존 모델을 다시 선택하면 새 값으로 갱신합니다. 실제 요청에는 서버의 모델별 한도가 적용됩니다.
4. 변경 대상과 기본 모델을 확인하고 적용합니다. 앱을 재시작하거나 새 세션을 열어 주세요.

자동 라우팅, 중국 모델 제외, 개발사별, 제품군별 구분은 서버에 같은 이름의 별칭이 등록되어 있을 때 사용합니다. 개별 모델과 Uncensored 그룹은 새 설정에서 직접 선택합니다. 과금과 실제 권한은 서버의 모델과 키 정책을 따릅니다. 이 도구는 서버에 새 모델을 등록하거나 키 권한을 변경하지 않습니다.

| 옵션 | 동작 |
| --- | --- |
| `--claude-default` | 이전 설정기의 모델과 인증을 Claude Code 기본 실행에 적용 |
| `--codex-default` | 기존 Codex 프로필과 시작 모델을 선택하거나 기본 연결 해제 |
| `--status` | 로컬 설치·설정 상태만 조회 |
| `--check` | 서버 주소와 키로 사용 가능한 모델 목록 조회. 추론 요청과 설정 저장 없음 |
| `--dry-run` | 실제 파일을 변경하지 않고 설정 과정과 변경 예정 경로 확인 |
| `--restore` | 이전 파일 백업 선택 및 복원. 백업 후 직접 수정한 파일이 있으면 중단 |
| `--version` | 실행 파일 버전 확인 |

## Codex 프로필과 기본 실행

앱 목록에서 Codex를 선택하고 기존 프로필을 고르거나 새 이름을 입력하세요. 예를 들어 `work`를 만들면 Codex 설정 폴더에 `work.config.toml`과 `work.models.json`이 생깁니다. 기존 `bogyie` 프로필도 다시 선택할 수 있습니다. 영문, 숫자, 밑줄, 하이픈을 최대 64자까지 쓸 수 있습니다. 첫 글자에는 하이픈을 쓸 수 없습니다.

- **기본 사용 예**를 선택하면 새 터미널에서 `codex`를 실행하고 `/model`로 LiteLLM 모델을 고를 수 있습니다. 기본 CLI, Desktop, IDE의 모델 목록과 요청 대상이 함께 바뀝니다. 기존 OpenAI 모델을 선택한 채 LiteLLM 모델만 추가하는 기능은 지원하지 않습니다.
- **기본 사용 아니요**를 선택하면 `codex --no-daemon --profile work`로 해당 프로필을 실행합니다. 현재 기본으로 쓰는 프로필에서 해제하면 이전 기본 연결과 모델 설정을 복원합니다.
- 기존 목록과 인증을 유지하고 기본 실행만 바꾸려면 `./setup-macos.sh --codex-default`를 실행하세요. Linux와 Windows도 같은 옵션을 사용합니다. 시작 모델은 프로필에 저장된 모델과 다르게 고를 수 있습니다. 해제할 때는 **기본 사용 해제**를 고릅니다. 이미 실행 중인 앱은 재시작하세요.

[Codex의 프로필 동작](https://developers.openai.com/codex/config-advanced/#profiles)에 맞춰 기본 사용 시 연결, 모델, 카탈로그, 추론 및 압축 관련 값만 `config.toml`에 반영합니다. 새 프로필에서 앱 도구를 끄는 설정은 전역에 복사하지 않습니다. 키 저장소는 서버 주소별로 공유하며 같은 서버의 키를 교체하면 해당 서버를 쓰는 다른 프로필에도 적용됩니다.

## 다른 도구

- **Pi**에서는 `pi --model bogyie/auto` 또는 `/model`을 사용합니다. **OpenCode**는 1.x와 2.x 설정을 구분하며 `opencode-bogyie`로 키를 전달합니다. 선택한 기본 모델도 변경합니다.
- **Claude Code**는 앱 목록에서 직접 체크합니다. 기본 연결이 LiteLLM으로 바뀌고 `claude`를 실행해 `/model`에서 등록한 모델을 고를 수 있습니다. 이전 버전 사용자는 `--claude-default`로 기존 목록을 이전할 수 있습니다. 설정기가 만든 예전 실행 파일은 백업 후 제거합니다.
- [모델 목록](https://code.claude.com/docs/en/settings-reference#modelpicker)은 Claude Code 2.1.242 이상에서 지원합니다. 사용자 `settings.json`에 `modelPicker`, 기본 모델, 게이트웨이 주소와 `apiKeyHelper`를 설정합니다. 키 자체는 저장하지 않습니다. [Anthropic의 공식 지원 범위](https://code.claude.com/docs/en/llm-gateway)는 Claude 모델이며 다른 모델로 연결되는 별칭은 경고가 나거나 일부 기능이 제한될 수 있습니다.
- **Claude Desktop**은 `~/.bogyie/claude-desktop.json`을 생성합니다. 앱에서 Developer → Configure Third-Party Inference → Import configuration으로 불러온 뒤 적용하고 재시작합니다. 가져오기 파일에 키 값은 없습니다. 지원하는 Claude 별칭이 필요합니다.
- **OpenAI CLI**는 `openai-bogyie`로 실행합니다. `responses create`에서 모델을 생략하면 선택한 기본 모델을 전달합니다. ChatGPT 데스크톱 앱은 감지만 합니다.

OpenCode와 OpenAI CLI용 실행 파일은 macOS·Linux의 `~/.local/bin`, Windows의 `%USERPROFILE%\.bogyie\bin`에 만듭니다. Windows에서는 이름 뒤에 `.cmd`를 붙입니다. PATH에 없으면 적용 화면에 나온 전체 경로를 사용하세요. 각 실행 파일에서 `--bogyie-models`로 선택 목록을 확인할 수 있습니다.

## 키와 백업

- 새 키는 적용할 때 서버별로 구분하여 macOS 키체인, Windows 자격 증명 관리자, Linux Secret Service에 저장합니다. Linux 데스크톱 키 저장소가 없으면 `LITELLM_KEY` 환경변수를 설정한 셸에서 실행하세요. 환경변수 방식은 클라이언트 실행 시에도 같은 변수가 필요합니다.
- 설정기 본체를 `~/.bogyie`에 복사해 앱의 인증 도우미로 사용합니다. 실행에 필요하므로 삭제하지 마세요. 마지막 서버 주소를 이 폴더에 보관합니다. 주소에 비밀 값을 넣지 마세요.
- 수정한 파일은 `~/.bogyie/backups`에 백업합니다. 이전 앱 설정에 기존 키가 들어 있을 수 있으므로 백업을 공유하지 마세요. 파일 복원은 OS 저장소에 넣은 키를 되돌리지 않습니다.
- 기존 Bogyie 제공자의 모델 목록은 선택한 목록으로 갱신합니다. 다른 제공자 설정은 유지합니다. 기존 세션을 전환하거나 다른 앱의 로그인 정보를 가져오지 않습니다.

## 개발

`go.mod`에 지정된 Go 버전으로 `go test ./...`와 `go vet ./...`를 실행합니다. macOS 또는 Linux에서 `./build.sh`를 실행하면 6개 릴리스 바이너리와 체크섬이 `dist/`에 생성됩니다. 릴리스 전에 `VERSION`과 저장소의 `SHA256SUMS`를 해당 빌드에 맞춰 갱신합니다. 외부 라이브러리 고지는 [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt)에 있습니다.

### 모델 입력 형식

서버가 `/v1/models`에서 `input_modalities` 또는 `supports_vision`을 제공하면 설정을 적용할 때 Codex와 Pi 목록에 모델별 이미지 지원을 반영합니다. 앱에 표시하는 입력 형식은 텍스트와 이미지입니다. 서버가 지원하는 다른 파일 형식은 해당 입력을 전송할 수 있는 클라이언트에서 사용하세요.
