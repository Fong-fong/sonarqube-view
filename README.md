# sona (sonarqube-view)

ดึง issues ที่ยังเปิดอยู่และ Quality Gate จาก SonarQube Community ผ่าน Web API เป็น binary ตัวเดียว ใช้ได้บน Windows, macOS และ Linux

| คำสั่ง | ได้อะไร |
|---|---|
| `sona tui` | ตาราง issues ใน terminal: `↑/↓` เลื่อน, `s` กรอง severity, `e` export, `r` reload, `q` ออก |
| `sona web [-addr 127.0.0.1:8080] [-every 5m]` | หน้าเว็บ issues: กรอง severity และค้นหา (message, rule, ไฟล์) โดย URL เปลี่ยนตาม filter แชร์ลิงก์ได้ มีปุ่ม reload จาก SonarQube หน้าเว็บ poll ทุก 30 วินาที (ถ้าข้อมูลไม่เปลี่ยนได้ 304) และ sona ดึง SonarQube เองทุก `-every` (`0` = เฉพาะตอนกด Reload) กด Ctrl+C แล้วปิดอย่างเรียบร้อย (exit 0) |
| `sona list [-json]` | issue ละบรรทัด คั่นด้วย tab: severity, type, `path:line`, rule, message (ไม่มี header) หรือ JSON Lines สำหรับ `jq` |
| `sona export [-o sonar-issues.md]` | checklist Markdown จัดกลุ่มตามไฟล์ (`path:line`, severity, rule, ลิงก์) ให้ AI แก้ ใช้ `-o -` เพื่อเขียนออก stdout |
| `sona ci [-out sonar-report] [-fail-on-gate=false]` | `gl-code-quality-report.json` + `index.html` และ exit 1 ถ้า gate เป็น `ERROR` |
| `sona version` | เวอร์ชันของ binary |

ทุกคำสั่งรับ `-task-file` (ค่าเริ่มต้น `.scannerwork/report-task.txt`) และ `-wait` (ค่าเริ่มต้น `5m`) ดู flag ทั้งหมดด้วย `sona <command> -h`

## sona tui

ถ้าไม่มี `SONAR_PROJECT_KEY` และไม่มี project key ในไฟล์ scanner, `sona tui` จะดึงรายการโปรเจกต์ที่ User Token เข้าถึงได้จาก SonarQube แล้วกรองด้วย `SONAR_PROJECT_INCLUDE` และแสดงเป็นการ์ดต่อโปรเจกต์: Quality Gate (กับ condition ที่ fail), จำนวน issue แยก type และ severity ใช้ `↑`/`↓` เลือกการ์ดแล้วกด `Enter` เพื่อเปิด issues กด `Esc` กลับหน้ารวม กด `f` ซ่อน/แสดงโปรเจกต์ที่ gate ผ่าน กด `r` โหลดรายการโปรเจกต์ใหม่ ตัวเลขในการ์ดโหลดใหม่เองทุก `-every` (ค่าเริ่มต้น `1m`, `0` = เฉพาะตอนกด `r`) แถบล่างบอกเวลาที่อัปเดตล่าสุด ถ้ามี project key อยู่แล้ว จะเปิดโปรเจกต์นั้นทันทีโดยไม่แสดงตัวเลือก

## sona web

หน้าแรกเป็นการ์ดต่อโปรเจกต์ที่ token มองเห็นใน SonarQube ตอนเริ่ม `sona web`: Quality Gate (กับ condition ที่ fail), จำนวน issue แยก type และ severity คลิกการ์ดเพื่อเปิด issues ของโปรเจกต์นั้น (`/issues?project=<key>`) แล้วกด **← All projects** กลับ กด **Hide passed projects** เพื่อดูเฉพาะตัวที่ไม่ผ่าน ตัวเลขในการ์ดถูก cache ไว้และอ่านจาก SonarQube ใหม่ทุก `-every` (ค่าเริ่มต้น `5m`) หรือเมื่อกด **Reload from SonarQube** หน้าเว็บ poll ทุก 30 วินาที `/issues` ที่ไม่ระบุ project จะเปิด `SONAR_PROJECT_KEY` หรือ project key จากไฟล์ scanner ถ้าอยู่ในรายการ ไม่เช่นนั้นเปิดโปรเจกต์แรกตามชื่อ ถ้าดึงรายการไม่สำเร็จ ยังเปิดโปรเจกต์ที่กำหนดไว้ได้

ตั้ง `SONAR_PROJECT_INCLUDE` เป็น Go regex เพื่อกรองรายการตาม **project key** (ค่าเริ่มต้นแสดงทั้งหมด) ในเว็บ `SONAR_PROJECT_KEY` จะใช้เป็นค่าเริ่มต้นได้เมื่อผ่านตัวกรอง ตัวกรองนี้ใช้กับรายการโปรเจกต์ในเว็บและ TUI เท่านั้น

```powershell
$env:SONAR_PROJECT_INCLUDE = '^developer-(cpc|cpm|ntl|serialize)-.*$'
sona web
```

ค่าเริ่มต้นเปิดเฉพาะเครื่องตัวเอง (`127.0.0.1`) token ของ SonarQube อยู่ในโปรเซส sona เท่านั้น ไม่ถูกส่งไปที่ browser
- ตอบเฉพาะ Host ที่เป็น `localhost`/`127.0.0.1`/`::1` หรือ host ใน `-addr` (กัน DNS rebinding) และปฏิเสธ POST ที่มาจากเว็บอื่น (`http.CrossOriginProtection`)
- กด **Details** เพื่อดูคำอธิบาย rule, โค้ดรอบบรรทัดที่พบ issue และคัดลอก `path:line` ปุ่มคัดลอกใช้ได้บน loopback หรือ HTTPS; โค้ดจะแสดงเมื่อ token มีสิทธิ์ **See Source Code**
- CSP แบบเข้ม (`script-src 'self'`) โดย htmx 4.0.2, Alpine CSP 3.17.5 และ CSS ฝังอยู่ใน binary
- ถ้าเปิดให้เครื่องอื่นเข้าถึงผ่าน `-addr` คนที่เชื่อมต่อได้จะอ่าน issues และตัวอย่าง source code ได้

## ใช้กับ pipe

ข้อมูลออก stdout ส่วนข้อความสถานะและ error ออก stderr จึงต่อกับคำสั่ง unix ได้ตรง ๆ:

```bash
sona list | grep BLOCKER | wc -l                 # นับ BLOCKER
sona list | cut -f1 | sort | uniq -c             # นับตาม severity
sona list | awk -F'\t' '$3 ~ /^internal\//'      # เฉพาะไฟล์ใต้ internal/
sona list -json | jq -r 'select(.severity=="BLOCKER") | .url'
sona export -o - | less
```

Ctrl+C (หรือ SIGTERM) จะยกเลิก request ที่ค้างอยู่ แล้วจบด้วย exit code 130 ไฟล์ report เขียนแบบ temp แล้ว rename จึงไม่มีไฟล์ที่เขียนค้างครึ่งทาง ถ้ากด Ctrl+C ครั้งที่สอง โปรแกรมจะหยุดทันที

Exit code: `0` สำเร็จ, `1` error หรือ gate ไม่ผ่าน (`sona ci`), `2` ใช้คำสั่งหรือ flag ผิด, `130` ถูกยกเลิก

## ติดตั้ง

เอาไฟล์จาก `dist/` (หรือหน้า release) ที่ตรงกับเครื่อง:

| เครื่อง | ไฟล์ |
|---|---|
| Windows | `sona-<ver>-windows-amd64.exe` (หรือ `arm64`) |
| macOS Apple Silicon / Intel | `sona-<ver>-darwin-arm64` / `sona-<ver>-darwin-amd64` |
| Linux | `sona-<ver>-linux-amd64` (หรือ `arm64`) |

เปลี่ยนชื่อเป็น `sona` (`sona.exe` บน Windows) แล้ววางไว้ใน `PATH` บน macOS/Linux ต้อง `chmod +x sona` ก่อน และบน macOS ถ้าโดน Gatekeeper บล็อกให้รัน `xattr -d com.apple.quarantine sona` (binary ยังไม่ได้ sign) ตรวจไฟล์ได้จาก `SHA256SUMS`

## Environment

- `SONAR_HOST_URL`: เช่น `https://sonar.example.com`
- `SONAR_TOKEN`: user token
- `SONAR_PROJECT_KEY`: ถ้าไม่ตั้ง จะอ่านจาก `.scannerwork/report-task.txt`

ถ้ามี `.scannerwork/report-task.txt` (รัน sonar-scanner ไปแล้ว) sona จะรอให้ server วิเคราะห์เสร็จก่อน เพื่อให้ได้ผลจาก scan รอบล่าสุด

## ใช้ในเครื่องให้ AI แก้

```powershell
$env:SONAR_HOST_URL="https://sonar.example.com"; $env:SONAR_TOKEN="<token>"; $env:SONAR_PROJECT_KEY="my-project"
sona export
```

รันจาก root ของ repo ที่จะแก้ แล้วบอก AI ว่า "แก้ issues ใน sonar-issues.md ทีละไฟล์ แล้วติ๊ก checkbox"
path ในไฟล์อ้างจาก root ของ project SonarQube (ถ้าตั้ง `sonar.projectBaseDir` เป็น subfolder ให้รันจาก folder นั้น)

## GitLab CI

**CI ของ repo นี้** ([.gitlab-ci.yml](.gitlab-ci.yml), image `golang:1.27`) รันใน MR, default branch และ tag:
- `test`: `go vet` และ `go test -race`
- `check-generated`: `make tailwind check-generated` ซึ่ง `*_templ.go` และ `app.css` ที่ commit ต้องตรงกับที่ build ใหม่
- `release` (เฉพาะ tag): `make release` แล้วเก็บ `dist/` เป็น artifact

**ใช้ sona ในโปรเจกต์อื่น:** ดู [examples/gitlab-ci.yml](examples/gitlab-ci.yml) GitLab Free แสดง Code Quality ใน MR widget ส่วน inline annotation ใน diff ต้องใช้ tier ที่สูงกว่า

## พัฒนา (Makefile ใช้เฉพาะตอน dev)

```powershell
make
```

แสดงรายการ target: `test`, `vet`, `build` (ได้ `bin/sona`), `tui` (รันจาก source), `generate` (สร้าง `*_templ.go` ใหม่), `css` (build `internal/web/static/app.css` ด้วย Tailwind), `check-generated` (ใช้ใน CI: ไฟล์ที่ generate ต้องตรงกับที่ commit), `dev` (live reload ทั้ง Go, templ และ CSS ที่ http://localhost:7331), `release` (cross-compile ทุก OS ลง `dist/` พร้อม `SHA256SUMS`), `clean`

Tailwind CSS ต้องเป็นเวอร์ชัน 4.3.5 เท่านั้น เพื่อให้ `app.css` build ออกมาเหมือนที่ commit ทุก byte บน Windows ติดตั้งด้วย:

```powershell
winget install --id TailwindLabs.TailwindCSS --version 4.3.5 --exact
```

บน Linux/macOS/CI ใช้ `make tailwind` ซึ่งดาวน์โหลดไฟล์จาก GitHub release ลง `bin/` และตรวจ sha256 ที่ pin ไว้

แก้หน้าเว็บที่ `internal/web/views.templ` แล้วรัน `make generate css` (class ของ Tailwind ที่สร้างแบบ dynamic ต้องเขียนเต็มไว้ใน `web.go` ด้วย) ส่วน `htmx.min.js` (sha256 `fd25ba3f…bc8aabd`) กับ `hx-ptag.min.js` (sha256 `1993b23e…de9ca069`) มาจาก tarball htmx 4.0.2 บน npm ที่ตรวจ integrity แล้ว อยู่ใน `internal/web/static/` พร้อม LICENSE

`internal/web/static/alpine-csp.min.js` (sha256 `48c170c9…8d8e92c36`) ตรงกับ `dist/cdn.min.js` ของ `@alpinejs/csp@3.17.5` จาก npm tarball ที่ตรวจ integrity แล้ว พร้อม `alpine.LICENSE` จาก tag `v3.17.5`

## License

MIT ดูที่ [LICENSE](LICENSE)
