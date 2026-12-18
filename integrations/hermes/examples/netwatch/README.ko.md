# netwatch

[English](README.md) · **한국어**

곁 네트워크 센서의 참고 구현이다. `netwatch.sh` 는 이 컴퓨터의 네트워크를 20초마다 재서 기록한다. 공유기(기본 게이트웨이)와 외부(1.1.1.1) ping, DNS 응답을 재고, 상태가 비정상으로 바뀌면 그 순간의 라우팅표, arp, 열린 소켓, 전원 상태를 스냅샷으로 남긴다. `netwatch_deck.py` 는 그 기록을 `netwatch` 묶음으로 만든다.

지금은 곁 서버가 둘 다 직접 하고(`internal/sensor/netwatch`) 「내 컴퓨터」 견본용 `netwatch` 를 올린다. 이 파일들은 집계 규칙의 원본으로 남는다. `TestSameAsPythonOriginal` 이 Go 판을 `netwatch_deck.py` 와 대조한다.

`netwatch_deck.py` 를 Hermes 루틴이나 다른 에이전트 작업으로 돌리지 않는다. 곁 센서가 맡은 묶음을 덮어쓰고, `deck-ui` 스킬도 에이전트에게 `netwatch`, `disk`, `system` 을 올리지 말라고 한다.

## 기록기를 손으로 돌리기

센서 규칙을 고칠 때 대조할 기록 파일을 얻으려는 경우에만.

맥:

```sh
install -m 755 netwatch.sh ~/.local/bin/netwatch.sh
sed "s#__HOME__#$HOME#" local.netwatch.plist > ~/Library/LaunchAgents/local.netwatch.plist # public-ok
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/local.netwatch.plist # public-ok
```

리눅스:

```sh
install -m 755 netwatch.sh ~/.local/bin/netwatch.sh
install -m 644 netwatch.service netwatch.timer ~/.config/systemd/user/
systemctl --user enable --now netwatch.timer
```

```sh
tail -f ~/Library/Logs/netwatch/$(date +%F).tsv     # 리눅스는 ~/.local/state/netwatch
```

기록은 30일 지나면 지운다. 공유기 관리 화면까지 스냅샷에 담으려면 `~/.config/netwatch/router-snapshot.sh` 를 실행 파일로 둔다(사용자가 관리 주소와 키를 줄 때만).
