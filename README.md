# sona (sonarqube-view)

ดึง issues ที่ยังเปิดอยู่และ Quality Gate จาก SonarQube Community ผ่าน Web API เป็น binary ตัวเดียว ใช้ได้บน Windows, macOS และ Linux

| คำสั่ง | ได้อะไร |
|---|---|
| `sona tui` | ตาราง issues ใน terminal: `↑/↓` เลื่อน, `s` กรอง severity, `e` export, `r` reload, `q` ออก |
| `sona export [-o sonar-issues.md]` | checklist Markdown จัดกลุ่มตามไฟล์ (`path:line`, severity, rule, ลิงก์) ให้ AI แก้ |
| `sona ci [-out sonar-report] [-fail-on-gate=false]` | `gl-code-quality-report.json` + `index.html` และ exit 1 ถ้า gate เป็น `ERROR` |
| `sona version` | เวอร์ชันของ binary |

ทุกคำสั่งรับ `-task-file` (ค่าเริ่มต้น `.scannerwork/report-task.txt`) และ `-wait` (ค่าเริ่มต้น `5m`) ดู flag ทั้งหมดด้วย `sona <command> -h`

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

ดู [examples/gitlab-ci.yml](examples/gitlab-ci.yml) GitLab Free แสดง Code Quality ใน MR widget ส่วน inline annotation ใน diff ต้องใช้ tier ที่สูงกว่า

## พัฒนา (Makefile ใช้เฉพาะตอน dev)

```powershell
make
```

แสดงรายการ target: `test`, `vet`, `build` (ได้ `bin/sona`), `tui` (รันจาก source), `release` (cross-compile ทุก OS ลง `dist/` พร้อม `SHA256SUMS`), `clean`
