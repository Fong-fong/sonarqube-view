# sona (sonarqube-view)

ดู issues ที่ยังเปิดอยู่และ Quality Gate จาก SonarQube Community ผ่าน Web API ด้วย binary ตัวเดียว ใช้ได้ทั้ง Windows, macOS และ Linux

| คำสั่ง | ได้อะไร |
|---|---|
| `sona tui` | ตาราง issues ใน terminal: `↑/↓` เลื่อน, `s` กรอง severity, `e` export, `r` reload, `q` ออก |
| `sona web [-addr 127.0.0.1:8080] [-every 5m]` | หน้าเว็บแสดง issues กรองตาม severity และค้นหาจาก message, rule หรือไฟล์ได้ (URL เปลี่ยนตาม filter จึงแชร์ลิงก์ได้) |
| `sona list [-json]` | issue ละบรรทัด คั่นด้วย tab: severity, type, `path:line`, rule, message (ไม่มี header) หรือ JSON Lines สำหรับ `jq` |
| `sona export [-o sonar-issues.md]` | checklist Markdown จัดกลุ่มตามไฟล์ (`path:line`, severity, rule, ลิงก์) สำหรับส่งให้ AI แก้ ใช้ `-o -` เพื่อเขียนออก stdout |
| `sona ci [-out sonar-report] [-fail-on-gate=false]` | สร้าง `gl-code-quality-report.json` กับ `index.html` และ exit 1 ถ้า gate เป็น `ERROR` |
| `sona version` | แสดงเวอร์ชัน |

ทุกคำสั่งรับ `-task-file` (ค่าเริ่มต้น `.scannerwork/report-task.txt`) และ `-wait` (ค่าเริ่มต้น `5m`) ดู flag ทั้งหมดด้วย `sona <command> -h`

## sona tui

ถ้าไม่ได้ระบุ project key (ทั้งใน `SONAR_PROJECT_KEY` และไฟล์ของ scanner) `sona tui` จะแสดงการ์ดของทุกโปรเจกต์ที่ token เข้าถึงได้ (กรองด้วย `SONAR_PROJECT_INCLUDE`) แต่ละการ์ดบอก Quality Gate พร้อม condition ที่ไม่ผ่าน และจำนวน issue แยกตาม type และ severity

| ปุ่ม | ทำอะไร |
|---|---|
| `↑`/`↓`, `Enter` | เลือกการ์ดแล้วเปิด issues |
| `Esc` | กลับหน้ารวม |
| `f` | ซ่อน/แสดงโปรเจกต์ที่ gate ผ่าน |
| `r` | โหลดรายการโปรเจกต์ใหม่ |

ตัวเลขในการ์ดโหลดใหม่ทุก `-every` (ค่าเริ่มต้น `1m`, `0` = โหลดเฉพาะตอนกด `r`) แถบล่างบอกเวลาที่อัปเดตล่าสุด ถ้าระบุ project key ไว้ จะเปิดโปรเจกต์นั้นทันที

## sona web

หน้าแรกเป็นการ์ดของโปรเจกต์ที่ token เข้าถึงได้ หน้าตาเหมือนใน TUI คลิกการ์ดเพื่อเปิด issues (`/issues?project=<key>`) กด **← All projects** เพื่อกลับ และกด **Hide passed projects** เพื่อดูเฉพาะโปรเจกต์ที่ไม่ผ่าน

- sona เก็บ cache ไว้และดึงจาก SonarQube ใหม่ทุก `-every` (ค่าเริ่มต้น `5m`, `0` = เฉพาะตอนกด **Reload from SonarQube**)
- หน้าเว็บ poll ทุก 30 วินาที ถ้าข้อมูลไม่เปลี่ยนจะได้ 304
- `/issues` ที่ไม่ระบุ project จะเปิด `SONAR_PROJECT_KEY` หรือ project key จากไฟล์ของ scanner ถ้าไม่มี จะเปิดโปรเจกต์แรกตามลำดับชื่อ ถ้าดึงรายการโปรเจกต์ไม่สำเร็จ ก็ยังเปิดโปรเจกต์ที่ระบุไว้ได้
- กด Ctrl+C เพื่อปิด server (exit 0)

ตั้ง `SONAR_PROJECT_INCLUDE` เป็น Go regex เพื่อกรองโปรเจกต์ตาม **project key** (ค่าเริ่มต้นแสดงทั้งหมด) ใช้กับรายการโปรเจกต์ทั้งในเว็บและ TUI

```powershell
$env:SONAR_PROJECT_INCLUDE = '^team-(api|web)-.*$'
sona web
```

### ความปลอดภัย

- ค่าเริ่มต้นเปิดให้เข้าได้จากเครื่องตัวเองเท่านั้น (`127.0.0.1`) token ของ SonarQube อยู่ในโปรเซส sona และไม่ถูกส่งไปที่ browser
- รับเฉพาะ Host ที่เป็น `localhost`, `127.0.0.1`, `::1` หรือ host ใน `-addr` (กัน DNS rebinding) และปฏิเสธ POST ที่มาจากเว็บอื่น (`http.CrossOriginProtection`)
- CSP แบบเข้ม (`script-src 'self'`) โดย htmx 4.0.2, Alpine CSP 3.17.5 และ CSS ฝังอยู่ใน binary
- ถ้าเปิดให้เครื่องอื่นเข้าผ่าน `-addr` ทุกคนที่เชื่อมต่อได้จะอ่าน issues และ source code ที่แสดงในหน้า Details ได้

กด **Details** เพื่อดูคำอธิบาย rule และโค้ดรอบบรรทัดที่พบ issue รวมถึงคัดลอก `path:line` ปุ่มคัดลอกใช้ได้บน loopback หรือ HTTPS ส่วนโค้ดจะแสดงเมื่อ token มีสิทธิ์ **See Source Code**

## ใช้กับ pipe

ข้อมูลออก stdout ส่วนสถานะและ error ออก stderr จึงต่อกับคำสั่ง unix ได้เลย:

```bash
sona list | grep BLOCKER | wc -l                 # นับ BLOCKER
sona list | cut -f1 | sort | uniq -c             # นับตาม severity
sona list | awk -F'\t' '$3 ~ /^internal\//'      # เฉพาะไฟล์ใต้ internal/
sona list -json | jq -r 'select(.severity=="BLOCKER") | .url'
sona export -o - | less
```

Ctrl+C (หรือ SIGTERM) ยกเลิก request ที่ค้างอยู่แล้วจบด้วย exit code 130 กดครั้งที่สองจะหยุดทันที ไฟล์ report เขียนลงไฟล์ชั่วคราวก่อนแล้วค่อย rename จึงไม่มีไฟล์ที่เขียนค้างครึ่งทาง

Exit code: `0` สำเร็จ, `1` error หรือ gate ไม่ผ่าน (`sona ci`), `2` ใช้คำสั่งหรือ flag ผิด, `130` ถูกยกเลิก

## ติดตั้ง

ดาวน์โหลดไฟล์ที่ตรงกับเครื่องจากหน้า release (หรือจาก `dist/` ถ้า build เอง):

| เครื่อง | ไฟล์ |
|---|---|
| Windows | `sona-<ver>-windows-amd64.exe` (หรือ `arm64`) |
| macOS Apple Silicon / Intel | `sona-<ver>-darwin-arm64` / `sona-<ver>-darwin-amd64` |
| Linux | `sona-<ver>-linux-amd64` (หรือ `arm64`) |

เปลี่ยนชื่อเป็น `sona` (`sona.exe` บน Windows) แล้ววางไว้ใน `PATH` บน macOS/Linux ต้อง `chmod +x sona` ก่อน ถ้า macOS Gatekeeper บล็อก ให้รัน `xattr -d com.apple.quarantine sona` (binary ยังไม่ได้ sign) ตรวจความถูกต้องของไฟล์ได้จาก `SHA256SUMS`

## Environment

- `SONAR_HOST_URL`: เช่น `https://sonar.example.com`
- `SONAR_TOKEN`: user token
- `SONAR_PROJECT_KEY`: ถ้าไม่ตั้ง จะอ่านจาก `.scannerwork/report-task.txt`
- `SONAR_PROJECT_INCLUDE`: Go regex สำหรับกรองรายการโปรเจกต์ (ไม่บังคับ)

ถ้ามี `.scannerwork/report-task.txt` (รัน sonar-scanner ไปแล้ว) sona จะรอให้ server วิเคราะห์เสร็จก่อน เพื่อให้ได้ผลจากการ scan รอบล่าสุด

## ให้ AI แก้ issues

```powershell
$env:SONAR_HOST_URL="https://sonar.example.com"; $env:SONAR_TOKEN="<token>"; $env:SONAR_PROJECT_KEY="my-project"
sona export
```

รันจาก root ของ repo ที่จะแก้ แล้วบอก AI ว่า "แก้ issues ใน sonar-issues.md ทีละไฟล์ แล้วติ๊ก checkbox" path ในไฟล์อ้างจาก root ของโปรเจกต์ใน SonarQube (ถ้าตั้ง `sonar.projectBaseDir` เป็น subfolder ให้รันจาก folder นั้น)

ถ้าใช้ Claude Code ให้ copy [skills/sona](skills/sona) ไปไว้ที่ `~/.claude/skills/sona` แล้ว agent จะรู้วิธีใช้ sona และขั้นตอนแก้ issues เอง

## GitLab CI

**ใช้ sona ในโปรเจกต์อื่น:** ดู [examples/gitlab-ci.yml](examples/gitlab-ci.yml) GitLab Free แสดง Code Quality ใน MR widget ได้ ส่วน inline annotation ใน diff ต้องใช้ tier ที่สูงกว่า

**CI ของ repo นี้** ([.gitlab-ci.yml](.gitlab-ci.yml), image `golang:1.27`):
- `test`: `go vet` และ `go test -race`
- `check-generated`: `make tailwind check-generated` ตรวจว่า `*_templ.go` และ `app.css` ที่ commit ตรงกับที่ build ใหม่
- `release` (เฉพาะ tag): `make release` แล้วเก็บ `dist/` เป็น artifact

## พัฒนา

`Makefile` ใช้เฉพาะตอนพัฒนา รัน `make` เพื่อดู target ทั้งหมด:

| Target | ทำอะไร |
|---|---|
| `test`, `vet` | รัน test และ `go vet` |
| `build` | build ได้ `bin/sona` |
| `tui` | รัน TUI จาก source |
| `generate` | สร้าง `*_templ.go` ใหม่ |
| `css` | build `internal/web/static/app.css` ด้วย Tailwind |
| `check-generated` | ตรวจว่าไฟล์ที่ generate ตรงกับที่ commit (ใช้ใน CI) |
| `dev` | live reload ทั้ง Go, templ และ CSS ที่ http://localhost:7331 |
| `release` | cross-compile ทุก OS ลง `dist/` พร้อม `SHA256SUMS` |
| `clean` | ลบไฟล์ที่ build |

ต้องใช้ Tailwind CSS 4.3.5 เท่านั้น เพื่อให้ `app.css` ออกมาตรงกับที่ commit ทุก byte บน Windows ติดตั้งด้วย:

```powershell
winget install --id TailwindLabs.TailwindCSS --version 4.3.5 --exact
```

บน Linux/macOS/CI ใช้ `make tailwind` ซึ่งดาวน์โหลดจาก GitHub release ลง `bin/` และตรวจ sha256 ที่ pin ไว้

แก้หน้าเว็บที่ `internal/web/views.templ` แล้วรัน `make generate css` (class ของ Tailwind ที่ประกอบแบบ dynamic ต้องเขียนชื่อเต็มไว้ใน `web.go` ด้วย)

### ไฟล์ JavaScript ที่ vendor ไว้

อยู่ใน `internal/web/static/` พร้อม LICENSE ของแต่ละตัว ทุกไฟล์มาจาก npm tarball ที่ตรวจ integrity แล้ว:

| ไฟล์ | ที่มา | sha256 |
|---|---|---|
| `htmx.min.js` | `htmx.org@4.0.2` | `fd25ba3f…bc8aabd` |
| `hx-ptag.min.js` | `htmx.org@4.0.2` | `1993b23e…de9ca069` |
| `alpine-csp.min.js` | `dist/cdn.min.js` ของ `@alpinejs/csp@3.17.5` (LICENSE จาก tag `v3.17.5`) | `48c170c9…8d8e92c36` |

## License

MIT ดูที่ [LICENSE](LICENSE)
