# 휴대폰 알림 (APNs)

[English](push.md) · **한국어**

곁 서버는 앱이 닫혀 있을 때 아이폰으로 알림을 보낼 수 있다. 에이전트가 작업을 끝냈을 때(성공이나 실패)와 승인이나 선택을 물을 때 보낸다. 루틴 실행 결과도 같고, 그 알림에는 결과의 첫 줄이 나온다. 작업이나 루틴 실행이 실패하면 알림은 실패했다는 말(루틴은 이름과 함께)만 보이고, 이유는 눌러서 여는 대화에 있다. 계속 실패하는 루틴은 잘 돌다가(또는 처음 돌아서) 실패한 첫 번만 알린다. 그 뒤의 실패는 저장만 하고, 한 번 잘 끝난 다음에 다시 실패하면 또 알린다. 이 상태는 서버가 루틴별로 기억하며 재시작해도 남는다. 에이전트가 실패라고 알리지 않았어도 본문이 프로그램 출력(스택 트레이스, `script failed`)이면 정해진 문구로 바꾼다. 앱이 열려 있으면 화면이 바로 보여 주므로 보내지 않는다. 앱이 백그라운드로 가면 iOS 가 웹소켓을 끊기 때문에, 서버는 그 폰에서 연결된 앱이 없는 것을 "그 폰의 앱이 닫혀 있다"로 본다.

기기 id 는 서버가 폰마다 발급한다(무작위 128비트, 소문자 16진수 32자). 직접 APNs 발송에서 올바른 `deviceId` 없이 `POST /api/devices` 를 부르면 그 계정에서 그 토큰이 이미 가진 id 를, 없으면 새로 만든다. 알림 중계에서는 발송 권한을 등록한다. 두 방식 모두 `200 {"deviceId": "…"}` 로 돌려준다. 토큰이나 발송 권한을 거듭 또는 동시에 등록해도 id 하나로 모인다. 앱은 그 값을 그 폰에만(백업에 넣지 않고) 간직하고, 이후 등록마다 `deviceId` 로 돌려보내며, 화면 연결을 열 때 `X-Kyeot-Device` 헤더로 보낸다. 서버마다 따로 발급하므로, 서버끼리 id 를 맞춰 보고 같은 폰이 연결돼 있다는 것을 알아낼 수 없다. 서버는 그 id 의 폰만 건너뛰고 주인의 다른 폰에는 보낸다. 소문자 16진수 32자가 아닌 헤더는 무시한다. 기기 id 는 한 계정 안에서만 맞춰 본다. 다른 계정의 같은 id 는 다른 기기이고, 등록을 막지도 않는다. 받은 `deviceId` 로 다시 등록하면 서버는 그 id 를 그대로 두고 기기의 행을 갱신한다. 직접 발송은 새 토큰을, 중계 방식은 발송 권한을 보관한다.

헤더가 없는 연결은 여전히 그 주인의 모든 폰을 조용히 만든다. 웹 탭, 이 서버에 아직 등록하지 않은 폰(알림 권한이 없거나 첫 등록이 끝나기 전), 옛 앱은 어느 폰인지 말할 수 없기 때문이다. 옛 앱은 발급받은 id 를 읽지 않으므로, 다른 폰에서 앱이 열려 있다고 해서 그 폰을 건너뛰지 않는다.

한 작업의 알림은 APNs `apns-collapse-id` 를 공유해서, 끝났다는 알림이 잠금 화면에 남은 확인 요청 알림을 대체한다. 직접 발송의 id 는 서버 id, 0 바이트, 작업 id 를 이은 값의 SHA-256 16진수다. 중계 서버도 서버와 작업 id 로 알림을 합칠 값을 만든다. 작업 id 는 한 서버 안에서만 유일하고, 폰 하나가 여러 서버에 연결될 수 있어서다. 같은 작업의 두 번째 확인 요청도 잠금 화면에서 첫 번째를 대체한다. 앱의 확인 요청 화면에는 둘 다 남는다. 방 신고와 입장 요청 알림은 collapse id 가 없다. 입장 요청은 data 에 `kind: "join"` 을 싣고, 누르면 요청을 처리하는 알림 화면이 열린다. 직접 발송에서 질문이 빈 확인 요청은 「확인이 필요해요」, 답이 빈 끝남 알림은 「답이 도착했어요」 라고 뜬다. 중계 서버는 앱 언어에 맞춰 알림 종류별로 정해진 문구를 만든다.

알림은 Apple 의 알림 서비스인 APNs(Apple Push Notification service)를 거친다. 곁 서버는 알림 중계 서버에 발송을 요청하거나 Apple Developer Program 에서 받은 알림 키로 직접 보낼 수 있다. 중계 방식으로 빌드한 앱은 설정된 중계 서버에, 직접 발송용 빌드는 곁 서버에 알림을 등록한다.

## 에이전트 알림 끄기

사람은 에이전트 하나의 알림을 통째로, 또는 종류만 끌 수 있다. 종류는 `answer`(작업 완료나 실패), `approval`, `routine`(루틴 결과, 실패 포함)이다. `PUT /api/push/mutes/{agentId}` 는 `{"off": bool, "kinds": [...]}` 를 받는다. `off` 는 `kinds` 와 상관없이 그 에이전트를 끄고, 다시 켜면 고른 종류가 돌아온다. `GET /api/push/mutes` 는 무언가 꺼진 에이전트만 `{"agents": {"<id>": {"off", "kinds"}}}` 로 준다. 선택은 서버에 사람별로 저장되어 그 사람의 모든 폰에 적용된다. 자기 에이전트와, 멤버로 들어간 방의 에이전트를 끌 수 있다. 가입 요청과 신고 알림은 끄지 않는다. 이 기능이 있는 서버는 features 에 `push.mute` 를 싣는다.

## 알림 중계 설정

중계 서버는 앱 번들 ID 에 맞는 APNs 키를 보관하고 곁 서버 대신 알림을 보낸다. 앱을 빌드할 때 알림 기능을 켜고 같은 중계 주소를 설정해야 한다.

곁 서버 환경변수 `KYEOT_PUSH_RELAY` 에 중계 서버 HTTPS 기본 주소를 넣는다. 자동 실행에 저장하려면 설정한 셸에서 `kyeot service install` 을 실행한다. 서버를 다시 켠다. `GET /version` 의 `features` 목록에 `push.relay` 가 있고 `pushRelay` 에 중계 주소가 나오는지 확인한다. 앱에 들어 있는 중계 주소와 서버가 알려 준 주소가 일치할 때만 앱이 발송 권한을 발급받는다.

기존 APNs 키 설정이 있으면 그 설정이 먼저 적용된다. 직접 발송 설정이 없는 경우 중계 주소를 주지 않거나 `KYEOT_PUSH_RELAY=off` 를 주거나 올바르지 않은 주소를 주면 알림을 끈다. 서버의 다른 기능은 계속 동작한다.

앱은 알림 권한을 확인하고 APNs 토큰을 중계 서버에 등록한 뒤, 확인 알림을 받은 것으로 등록을 증명한다. 연결한 곁 서버마다 이 폰에 알림을 보낼 수 있는 권한(grant)을 발급받아 `POST /api/devices` 로 곁 서버에 등록한다. 요청에는 `relay_grant` 와 기존 기기 id(`deviceId`, 있는 경우)를 담는다. 곁 서버는 기기 id 를 돌려주고 앱이 열려 있는 폰을 건너뛸 때 쓴다. 곁 서버에는 발송 권한이 저장된다.

곁 서버는 알림 종류와 화면을 여는 데 필요한 id 만 보낸다. 중계 서버가 알림 문구를 만들어 Apple 로 보낸다. 앱은 중계 서버에서 발송 권한을 취소하고 곁 서버에 `DELETE /api/devices/relay/{grantId}` 로 등록 삭제를 요청할 수 있다. `grantId` 는 발송 권한에 들어 있는 22자 id 이며 비밀값은 포함하지 않는다. 알림 발송 중 중계 서버가 401 또는 410 으로 응답하면 곁 서버는 그 등록을 지운다. 전송 횟수 제한(429)이나 중계 서버의 일시 오류가 나면 등록을 유지한다. 알림 발송 오류가 나도 에이전트 작업과 폰의 실시간 연결은 계속된다.

중계 서버를 직접 운영하려면 직접 서명한 앱 빌드의 번들 ID 에 맞는 APNs 키가 필요하다. 앱 빌드와 곁 서버에 같은 중계 주소를 설정한다.

## 직접 APNs 발송 설정

Apple Developer 사이트의 Certificates, Identifiers & Profiles 에서 Keys 로 들어가 새 키를 만들고 Apple Push Notifications service (APNs) 를 체크한다. 내려받은 `AuthKey_<키ID>.p8` 은 한 번만 받을 수 있으니 잃어버리지 않게 둔다. 키 ID 는 키 상세 화면에, 팀 ID 는 Membership 화면에 있다. 번들 ID 가 `app.kyeot` 가 아니면 그 값도 적어 둔다.

키 파일은 서버 맥의 설정 폴더에 두고 본인만 읽게 한다.

```sh
mkdir -p ~/.config/kyeot
mv ~/Downloads/AuthKey_*.p8 ~/.config/kyeot/apns.p8
chmod 600 ~/.config/kyeot/apns.p8
```

키 ID 와 팀 ID 는 `~/.config/kyeot/apns.env` 에 적는다. 이 파일도 권한을 600 으로 둔다.

```sh
cat > ~/.config/kyeot/apns.env <<'EOF'
KYEOT_APNS_KEY_ID=ABCDE12345
KYEOT_APNS_TEAM_ID=FGHIJ67890
# 번들 ID 가 다를 때만
# KYEOT_APNS_TOPIC=app.kyeot
EOF
chmod 600 ~/.config/kyeot/apns.env
```

`kyeot` 은 이 두 파일을 스스로 읽지 않는다. 띄울 때 `KYEOT_APNS_KEY`(키 파일 경로)와 `KYEOT_APNS_KEY_ID`, `KYEOT_APNS_TEAM_ID` 를 환경변수로 넘긴다. 셋이 다 있어야 켜지고, 일부만 있으면 무엇이 빠졌는지 `push off:` 줄로 남긴다. `kyeot service install` 은 그때 셸에 있는 이 변수들을 서비스 파일에 적으므로 아래처럼 한 번 등록하면 된다.

```sh
set -a; . ~/.config/kyeot/apns.env; set +a
KYEOT_APNS_KEY=~/.config/kyeot/apns.p8 kyeot service install
```

서버를 다시 띄우고 로그에 `push on: APNs (topic …)` 한 줄이 나오면 된 것이다. 키 파일을 못 읽거나 형식이 틀리면 `push off:` 로 시작하는 줄이 나오고 서버는 알림 없이 계속 돈다. 키 내용과 서명한 토큰은 로그에 남기지 않고, 기기 토큰은 앞 8자만 남긴다.

```sh
launchctl kickstart -k gui/$(id -u)/app.kyeot.server
```

## 직접 발송의 기기별 APNs 서버

Xcode 에서 직접 설치한 개발 빌드는 sandbox 서버로, TestFlight 나 App Store 빌드는 production 서버로 받아야 한다. 앱이 기기를 등록할 때 `env` 로 어느 쪽인지 알려 주고, 서버는 기기마다 저장된 값으로 고른다. APNs 가 410 이나 `Unregistered` 로 답하면 서버는 그 기기를 지운다. 앱이 다시 열리면 새로 등록한다. `BadDeviceToken` 은 환경을 잘못 고른 때도 같은 답이 오므로 다른 환경으로 한 번 더 보내 보고, 그쪽에서도 같은 답일 때만 지운다. 그쪽으로 가면 알림은 간 것이고 `ErrWrongEnv` 로 알린다.

일시 오류는 다시 보낸다. 429 와 5xx, 망 오류는 0.5초와 2초 뒤에 두 번 더 보내고, 서명 토큰(JWT)이 만료됐거나 틀렸다는 403(`ExpiredProviderToken`, `InvalidProviderToken`)이면 토큰을 새로 서명해 한 번 더 보낸다. 서명 토큰은 벽시계로 50분마다 바꾼다. 맥이 잠든 사이에도 시간이 흐른 것으로 친다.

## 앱 쪽

앱은 `KYEOT_PUSH=1` 로 빌드해야 알림 권한을 묻고 기기를 등록한다.

스위치를 따로 둔 까닭은 무료 Apple ID(Personal Team) 때문이다. 알림을 받으려면 앱에 `aps-environment` 권한이 들어가야 하는데, 무료 팀은 이 권한으로 서명하지 못해 설치 자체가 깨진다. 그리고 `expo-notifications` 는 설치만 돼 있어도 이 권한을 넣는다. 그래서 `app/app.config.js` 가 스위치가 꺼져 있으면 권한을 빼고, 켜져 있으면 플러그인을 넣는다. 꺼진 앱은 알림 코드를 아예 부르지 않는다(`app/src/lib/push.ts`).

가입한 뒤에는 `app/app.json` 의 `ios.appleTeamId` 를 유료 팀 ID 로 바꾸고 이렇게 설치한다. Xcode 에서 설치한 빌드는 sandbox 서버를 쓴다.

```sh
KYEOT_PUSH=1 sh scripts/ios-install.sh
```

TestFlight 나 App Store 로 낼 빌드는 `KYEOT_PUSH_ENV=production` 을 함께 준다. 중계 방식을 쓰려면 앱 빌드 때 `KYEOT_PUSH_RELAY` 에 중계 주소도 넣는다. 중계용 앱은 그 주소에만 토큰을 등록하고 중계 주소를 알려 주지 않거나 다른 주소를 알려 준 곁 서버를 건너뛴다. 중계 주소 없이 빌드한 직접 발송용 앱은 기존처럼 알림 권한을 확인하고 기기 토큰을 `POST /api/devices` 로 맡긴다. 알림을 누르면 연결된 화면이 열린다. 앱이 꺼져 있다가 알림으로 열린 경우도 같다.

스위치가 제대로 먹는지는 prebuild 결과로 확인한다. 꺼져 있으면 아래 명령이 0 을 낸다.

```sh
cd app && npx expo prebuild -p ios && grep -c aps-environment ios/kyeot/kyeot.entitlements
```
