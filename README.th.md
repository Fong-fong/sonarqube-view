# sona

[English](README.md) · **ภาษาไทย**

sona แสดง issues ที่ยังเปิดอยู่และ Quality Gate ของโปรเจกต์ใน SonarQube ได้ทั้งใน terminal, หน้าเว็บบนเครื่อง, ใน CI หรือเป็น checklist ให้ AI coding agent ไล่แก้ เป็น binary ตัวเดียวที่ใช้ได้บน Windows, macOS และ Linux และคุยกับ SonarQube ผ่าน Web API เท่านั้น

ใช้ได้กับ SonarQube Server และ SonarQube Community Build รองรับทั้ง server ที่เก่ากว่า 10.4 และ issue model แบบใหม่ที่ใช้ "impacts" แทน severity และ type

| คำสั่ง | ได้อะไร |
|---|---|
| `sona tui` | ตาราง issues แบบโต้ตอบใน terminal หรือหน้ารวมของทุกโปรเจกต์ |
| `sona web` | หน้าเว็บบนเครื่อง มีการ์ดโปรเจกต์ ตัวกรอง การค้นหา และรายละเอียด rule |
| `sona list` | issue ละบรรทัด (TSV) หรือ JSON Lines สำหรับ `grep`, `awk` และ `jq` |
| `sona export` | checklist Markdown จัดกลุ่มตามไฟล์ สำหรับให้ AI แก้ |
| `sona ci` | GitLab Code Quality JSON และรายงาน HTML, exit 1 ถ้า gate ไม่ผ่าน |
| `sona version` | แสดงเวอร์ชัน |

![sona tui: การ์ดของแต่ละโปรเจกต์ พร้อม Quality Gate และจำนวน issue](docs/images/tui-dashboard.svg)

## เริ่มต้นใช้งาน

1. สร้าง user token ใน SonarQube (**My Account → Security**) token ต้องมีสิทธิ์ **Browse** ในโปรเจกต์ที่ต้องการดู และ **See Source Code** ถ้าอยากเห็นโค้ดใน `sona web`
2. ตั้งค่า environment:

   ```bash
   # macOS / Linux (bash, zsh)
   export SONAR_HOST_URL="https://sonar.example.com"
   export SONAR_TOKEN="<token>"
   ```

   ```powershell
   # Windows PowerShell
   $env:SONAR_HOST_URL = "https://sonar.example.com"
   $env:SONAR_TOKEN = "<token>"
   ```

3. รัน `sona tui` หรือ `sona web` ถ้าไม่ได้ระบุ project key ทั้งสองคำสั่งจะเริ่มที่หน้ารวมของทุกโปรเจกต์ที่ token เข้าถึงได้

## ติดตั้ง

### รันจาก source (ได้โค้ดล่าสุดเสมอ)

ต้องมี [Go](https://go.dev/dl/) 1.27 ขึ้นไป (บน macOS ใช้ `brew install go` ได้)

```bash
git clone https://github.com/Fong-fong/sonarqube-view.git
cd sonarqube-view
go run ./cmd/sona tui        # หรือ go run ./cmd/sona web, ... list, ...
```

`go run` compile ใหม่ทุกครั้งที่รัน หลัง `git pull` จึงได้โค้ดใหม่ทันทีโดยไม่ต้อง build ถ้าอยากเรียกจาก folder ไหนก็ได้ ให้เพิ่ม function นี้ใน `~/.zshrc` หรือ `~/.bashrc` ซึ่งจะ build ใหม่เฉพาะเมื่อโค้ดเปลี่ยน (Go cache ไว้) และรันใน folder ปัจจุบัน `.scannerwork/` และไฟล์ที่ export จึงอยู่ในที่ที่ควรเป็น:

```bash
sona() { go -C /path/to/sonarqube-view build -o "$HOME/.cache/sona-dev" ./cmd/sona && "$HOME/.cache/sona-dev" "$@"; }
```

### ติดตั้งด้วย Go

```bash
go install github.com/Fong-fong/sonarqube-view/cmd/sona@latest
```

ได้ `sona` อยู่ใน `$(go env GOPATH)/bin` รันคำสั่งเดิมอีกครั้งเพื่ออัปเดต

### build เป็น binary

```bash
make build          # ได้ bin/sona
```

### ดาวน์โหลดจากหน้า release

เลือกไฟล์ที่ตรงกับเครื่อง:

| เครื่อง | ไฟล์ |
|---|---|
| Windows | `sona-<ver>-windows-amd64.exe` (หรือ `arm64`) |
| macOS Apple Silicon / Intel | `sona-<ver>-darwin-arm64` / `sona-<ver>-darwin-amd64` |
| Linux | `sona-<ver>-linux-amd64` (หรือ `arm64`) |

เปลี่ยนชื่อเป็น `sona` (`sona.exe` บน Windows) แล้ววางไว้ใน `PATH` บน macOS และ Linux ต้อง `chmod +x sona` ก่อน binary สำหรับ macOS ยังไม่ได้ sign ถ้า Gatekeeper บล็อก ให้รัน `xattr -d com.apple.quarantine sona` ตรวจ checksum ได้จาก `SHA256SUMS`

## การตั้งค่า

| ตัวแปร | ความหมาย |
|---|---|
| `SONAR_HOST_URL` | ที่อยู่ SonarQube เช่น `https://sonar.example.com` |
| `SONAR_TOKEN` | user token |
| `SONAR_PROJECT_KEY` | โปรเจกต์ที่จะเปิด ไม่บังคับ ถ้าไม่ตั้ง sona จะอ่านจาก `.scannerwork/report-task.txt` และ `tui`/`web` จะแสดงทุกโปรเจกต์ |
| `SONAR_PROJECT_INCLUDE` | Go regex สำหรับกรองรายการโปรเจกต์ตาม **project key** (ไม่บังคับ) |

ถ้ามี `.scannerwork/report-task.txt` (เพิ่งรัน `sonar-scanner` ไป) sona จะรอให้ server วิเคราะห์รอบนั้นเสร็จก่อน จึงได้ผลจากการ scan ครั้งนี้ ไม่ใช่ครั้งก่อน

ทุกคำสั่งรับ `-task-file` (ค่าเริ่มต้น `.scannerwork/report-task.txt`) และ `-wait` (ค่าเริ่มต้น `5m`) ดู flag ทั้งหมดด้วย `sona <command> -h`

## sona tui

ถ้าระบุ project key ไว้ TUI จะเปิด issues ของโปรเจกต์นั้น:

| ปุ่ม | ทำอะไร |
|---|---|
| `↑`/`↓` | เลื่อน |
| `s` | เปลี่ยนตัวกรอง severity |
| `e` | export `sonar-issues.md` |
| `r` | โหลดใหม่ |
| `q` | ออก |

ถ้าไม่ได้ระบุ จะแสดงการ์ดของแต่ละโปรเจกต์ บอก Quality Gate พร้อม condition ที่ไม่ผ่าน และจำนวน issue แยกตาม type และ severity

| ปุ่ม | ทำอะไร |
|---|---|
| `↑`/`↓`, `Enter` | เลือกการ์ดแล้วเปิด issues |
| `Esc` | กลับหน้ารวม |
| `f` | ซ่อน/แสดงโปรเจกต์ที่ gate ผ่าน |
| `r` | โหลดรายการโปรเจกต์ใหม่ |

การ์ดโหลดใหม่ทุก `-every` (ค่าเริ่มต้น `1m`, `0` = โหลดเฉพาะตอนกด `r`) ส่วนหน้ารายการ issues โหลดใหม่เฉพาะตอนกด `r`

![sona tui: issues ของโปรเจกต์เดียว เรียง BLOCKER ก่อน](docs/images/tui-issues.svg)

## sona web

```bash
sona web                          # http://127.0.0.1:8080
sona web -addr 127.0.0.1:9000 -every 10m
```

หน้าแรกเป็นการ์ดโปรเจกต์แบบเดียวกับใน TUI คลิกการ์ดเพื่อดู issues (`/issues?project=<key>`) ซึ่งกรองตาม severity และค้นหาจาก message, rule หรือไฟล์ได้ URL เปลี่ยนตามตัวกรอง จึงแชร์ลิงก์ได้ กด **Details** เพื่อดูคำอธิบาย rule และโค้ดรอบจุดที่พบ issue

![sona web: issues ของโปรเจกต์เดียว พร้อมตัวกรอง severity และช่องค้นหา](docs/images/web-issues.png)

- sona เก็บ cache ไว้และดึงจาก SonarQube ใหม่ทุก `-every` (ค่าเริ่มต้น `5m`, `0` = เฉพาะตอนกด **Reload from SonarQube**)
- หน้าเว็บ poll ทุก 30 วินาที ถ้าข้อมูลไม่เปลี่ยนจะได้ `304 Not Modified`
- รายการโปรเจกต์อ่านครั้งเดียวตอนเริ่ม sona ถ้ามีโปรเจกต์ใหม่ให้รัน sona ใหม่
- กด Ctrl+C เพื่อปิด server (exit 0)

แสดงเฉพาะบางโปรเจกต์:

```bash
SONAR_PROJECT_INCLUDE='^team-(api|web)-.*$' sona web
```

### ความปลอดภัย

- ค่าเริ่มต้น sona รับการเชื่อมต่อจาก `127.0.0.1` เท่านั้น token ของ SonarQube อยู่ในโปรเซส sona และไม่ถูกส่งไปที่ browser
- รับเฉพาะ Host ที่เป็น `localhost`, `127.0.0.1`, `::1` หรือ host ใน `-addr` (กัน DNS rebinding) และปฏิเสธ POST ที่มาจากเว็บอื่น
- หน้าเว็บใช้ CSP แบบเข้ม (`script-src 'self'`) htmx, Alpine และ CSS ฝังอยู่ใน binary ไม่โหลดจาก CDN
- ถ้าเปิดให้เครื่องอื่นเข้าผ่าน `-addr` ทุกคนที่เชื่อมต่อได้จะอ่าน issues และ source code ในหน้า **Details** ได้

## ใช้กับ pipe และ script

ข้อมูลออก stdout ส่วนสถานะออก stderr จึงต่อกับคำสั่ง shell ได้เลย:

```bash
sona list | grep BLOCKER | wc -l                 # นับ BLOCKER
sona list | cut -f1 | sort | uniq -c             # นับตาม severity
sona list | awk -F'\t' '$3 ~ /^internal\//'      # เฉพาะไฟล์ใต้ internal/
sona list -json | jq -r 'select(.severity=="BLOCKER") | .url'
sona export -o - | less
```

คอลัมน์ของ `sona list` คือ severity, type, `path:line`, rule และ message (ไม่มี header)

Ctrl+C (หรือ SIGTERM) ยกเลิก request ที่ค้างอยู่แล้วจบด้วย exit code 130 กดครั้งที่สองจะหยุดทันที ไฟล์ report เขียนลงไฟล์ชั่วคราวก่อนแล้วค่อย rename จึงไม่มีไฟล์ที่เขียนค้างครึ่งทาง

Exit code: `0` สำเร็จ, `1` error หรือ gate ไม่ผ่าน (`sona ci`), `2` ใช้คำสั่งหรือ flag ผิด, `130` ถูกยกเลิก

## ให้ AI แก้ issues

```bash
export SONAR_PROJECT_KEY="my-project"
sona export                       # ได้ sonar-issues.md
```

รันจาก root ของ repo ที่จะแก้ แล้วบอก agent ว่า "แก้ issues ใน sonar-issues.md ทีละไฟล์ แล้วติ๊ก checkbox" path ในไฟล์อ้างจาก root ของโปรเจกต์ใน SonarQube ถ้าตั้ง `sonar.projectBaseDir` เป็น subfolder ให้รัน sona จาก folder นั้น

ถ้าใช้ Claude Code ให้ copy [skills/sona](skills/sona) ไปไว้ที่ `~/.claude/skills/sona` แล้ว agent จะรู้วิธีใช้ sona และขั้นตอนไล่แก้ issues เอง

## GitLab CI

ดู [examples/gitlab-ci.yml](examples/gitlab-ci.yml) `sona ci` เขียน `gl-code-quality-report.json` และ `index.html` ลงใน `-out` (ค่าเริ่มต้น `sonar-report`) และทำให้ job fail เมื่อ gate เป็น `ERROR` (ปิดได้ด้วย `-fail-on-gate=false`) GitLab Free แสดง Code Quality ใน merge request widget ส่วน inline annotation ใน diff ต้องใช้ tier ที่สูงกว่า

## พัฒนา

`Makefile` ใช้เฉพาะตอนพัฒนา รัน `make` เพื่อดู target ทั้งหมด:

| Target | ทำอะไร |
|---|---|
| `test`, `vet` | รัน test และ `go vet` |
| `build` | build ได้ `bin/sona` |
| `tui` | รัน TUI จาก source |
| `generate` | สร้าง `*_templ.go` ใหม่จากไฟล์ `.templ` |
| `css` | build `internal/web/static/app.css` ด้วย Tailwind |
| `check-generated` | ตรวจว่าไฟล์ที่ generate ตรงกับที่ commit (ใช้ใน CI) |
| `dev` | live reload ทั้ง Go, templ และ CSS ที่ http://localhost:7331 |
| `release` | cross-compile ทุก platform ลง `dist/` พร้อม `SHA256SUMS` |
| `clean` | ลบไฟล์ที่ build |

โครงสร้างโค้ด:

| Path | มีอะไร |
|---|---|
| `cmd/sona` | `main`: จัดการ signal และ exit code เท่านั้น |
| `internal/cli` | คำสั่งและ flag, การเชื่อมส่วนต่าง ๆ, exit code |
| `internal/core` | domain types และทุกการตัดสินใจ เป็น pure function (ไม่มี I/O มี test บังคับไว้) |
| `internal/sonar` | HTTP client สำหรับ Web API ของ SonarQube |
| `internal/store` | การอ่านข้อมูลหนึ่งโปรเจกต์ที่ใช้ร่วมกันและโหลดใหม่ได้ |
| `internal/report` | สร้าง TSV, JSON Lines, Markdown, Code Quality JSON และ HTML (pure) |
| `internal/tui` | `sona tui`: หน้ารวม (`picker.go`) และตาราง issues (`issues.go`) |
| `internal/web` | `sona web`: handler, templ view และไฟล์ static ที่ฝังไว้ |
| `internal/atomicfile` | เขียนไฟล์ report ผ่านไฟล์ชั่วคราวแล้ว rename |

หน้าเว็บอยู่ที่ `internal/web/views.templ` แก้แล้วรัน `make generate css` class ของ Tailwind ที่ประกอบแบบ dynamic ต้องเขียนชื่อเต็มไว้ใน `web.go` ด้วย

`app.css` ต้อง build ออกมาตรงกับที่ commit ทุก byte จึงใช้ Tailwind CSS 4.3.5 เท่านั้น บน Linux, macOS และ CI ใช้ `make tailwind` ซึ่งดาวน์โหลดลง `bin/` และตรวจ sha256 ที่ pin ไว้ (macOS มี `make`, `curl` และ `shasum` อยู่แล้ว) บน Windows:

```powershell
winget install --id TailwindLabs.TailwindCSS --version 4.3.5 --exact
```

CI ของ repo นี้ ([.gitlab-ci.yml](.gitlab-ci.yml)) รัน `go vet` และ `go test -race` ตรวจไฟล์ที่ generate และ build release เมื่อสร้าง tag

### ไฟล์ JavaScript ที่ vendor ไว้

อยู่ใน `internal/web/static/` พร้อม LICENSE ของแต่ละตัว ทุกไฟล์มาจาก npm tarball ที่ตรวจ integrity แล้ว:

| ไฟล์ | ที่มา | sha256 |
|---|---|---|
| `htmx.min.js` | `htmx.org@4.0.2` | `fd25ba3f…bc8aabd` |
| `hx-ptag.min.js` | `htmx.org@4.0.2` | `1993b23e…de9ca069` |
| `alpine-csp.min.js` | `dist/cdn.min.js` ของ `@alpinejs/csp@3.17.5` (LICENSE จาก tag `v3.17.5`) | `48c170c9…8d8e92c36` |

## License

MIT ดูที่ [LICENSE](LICENSE)
