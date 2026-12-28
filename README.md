<div align="center">

# 🦖 Dino Cron

**A robust, production-ready Go service for managing, monitoring, and automating scheduled tasks.**

[![CI](https://github.com/HugManh/cronjob/actions/workflows/ci.yml/badge.svg)](https://github.com/HugManh/cronjob/actions/workflows/ci.yml)
[![Docker](https://github.com/HugManh/cronjob/actions/workflows/docker.yml/badge.svg)](https://github.com/HugManh/cronjob/actions/workflows/docker.yml)
[![Go Version](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

</div>

---

## ✨ Features

| Feature | Description |
|---|---|
| 🗓️ **Task Scheduling** | Create and manage cron jobs with full CRUD support |
| ▶️ **Live Controls** | Enable / disable tasks instantly via UI or API |
| 🔔 **Slack Alerts** | Automated notifications to your Slack workspace |
| **AI subscription reminders** | Track renewal dates and get Telegram reminders |
| 🗄️ **PostgreSQL** | Persistent task storage powered by GORM |
| 🌐 **Web Dashboard** | Clean Vanilla JS UI for real-time monitoring |
| 🐳 **Docker Ready** | Multi-stage image, docker compose for local setup |

---

## 🛠️ Tech Stack

- **Language**: Go 1.24
- **Web Framework**: [Gin](https://github.com/gin-gonic/gin)
- **ORM**: [GORM](https://gorm.io) + PostgreSQL 16
- **Scheduler**: [robfig/cron v3](https://github.com/robfig/cron)
- **Notifications**: [slack-go/slack](https://github.com/slack-go/slack)
- **Logging**: [Logrus](https://github.com/sirupsen/logrus)

---

## Nhắc hạn gói AI

1. Mở [Gói AI](http://localhost:8080/view/subscriptions/) rồi chọn **Thêm gói**. Nhập tên, ngày hết hạn hoặc gia hạn, số suất và ghi chú. Ví dụ, thêm **ChatGPT Business** với **5** suất nếu đó là số suất của workspace.
2. Đánh dấu **Ngày đã được xác nhận** sau khi đối chiếu trang thanh toán và bật **Nhắc qua Telegram** cho gói cần theo dõi.
3. Tạo bot bằng [BotFather](https://t.me/BotFather), mở chat với bot và gửi `/start`. Thêm `TELEGRAM_BOT_TOKEN` và `TELEGRAM_CHAT_ID` vào `.env` theo `.env.template`, rồi khởi động lại. Nếu đang dùng Subscription Manager, có thể dùng lại cấu hình bot từ file `.env` cũ; giữ các giá trị này ngoài Git.

```bash
docker compose up -d --build app
```

Chọn ngày gia hạn trong tab **Thông tin**, rồi bấm **Thêm lịch nhắc** trong tab **Lịch nhắc**. Biểu mẫu lịch mới điền sẵn một lần lúc 08:00 giờ Việt Nam, trước 1 ngày. Chọn **Hằng ngày** để nhắc mỗi ngày từ mốc đã chọn đến ngày liền trước ngày gia hạn. Cron kiểm tra mỗi phút và chỉ thử lại trong ngày có lịch nhắc. Lịch sử trong **Gói AI** hiển thị các lần gửi đã xác nhận gần nhất.

Ứng dụng tự tạo bảng mới khi khởi động. Tài khoản PostgreSQL cần quyền tạo bảng cho lần nâng cấp. Với các gói đang lưu trong Subscription Manager (SQLite), nhập lại ngày đã kiểm tra vào **Gói AI** và tắt nhắc ở ứng dụng cũ trước khi bật gửi Telegram ở đây nếu cả hai cùng theo dõi một gói. Ngày gia hạn được quản lý thủ công trên giao diện.

Ứng dụng quản trị hiện dùng mạng tin cậy. Nếu chỉ dùng trên máy đang chạy Docker, cấu hình cổng Compose để chỉ lắng nghe trên loopback.

## Quản lý bot Telegram

Mở **Bot Telegram** từ trang chủ, chọn **Thêm bot** và nhập token do BotFather cấp. Mỗi bot có lời chào và trạng thái trả lời riêng. Dùng **Mở chat** để lấy liên kết gửi cho người dùng. Trong chat riêng, gửi `/start`, bấm **Thêm gói AI**, chọn ngày trên lịch rồi gửi tên gói, số suất và giờ nhắc tùy chọn theo mẫu của bot. Lệnh `/addgoi Tên gói | DD/MM/YYYY | số suất` cũng hỗ trợ nhập nhanh. Dùng `/goiai` để xem mã gói, `/gionhac MÃ_GÓI HH:MM` để đổi giờ và `/lichnhac MÃ_GÓI SỐ_NGÀY motlan|lap` để đổi lịch lặp.

Ứng dụng nhận tin nhắn bằng polling. Dừng dịch vụ đang nhận tin nhắn hoặc gỡ webhook của bot ở dịch vụ cũ trước khi kết nối. Token bot được lưu trong PostgreSQL và không hiển thị lại trong giao diện. Gói thêm trong Telegram được nhắc qua đúng bot và chat đã tạo gói. Gói thêm trên web dùng `TELEGRAM_BOT_TOKEN` và `TELEGRAM_CHAT_ID`.

---

## 🚀 Quick Start (Docker)

> **Recommended:** The fastest way to run the full stack locally.

**1. Copy the environment template:**
```bash
cp .env.template .env
# Edit .env and fill in any values you want to override
```

**2. Start the app and database:**
```bash
docker compose up -d
```

**3. Open the dashboard:**
```
http://localhost:8080
```

**Stop everything:**
```bash
docker compose down
```

---

## 🔧 Local Development

### Prerequisites
- [Go 1.24+](https://go.dev/dl/)
- [PostgreSQL 16+](https://www.postgresql.org/download/)

### Setup
```bash
# 1. Clone the repository
git clone https://github.com/HugManh/cronjob.git && cd cronjob

# 2. Copy environment config
cp .env.template .env

# 3. Download dependencies
go mod tidy

# 4. Run the server
make run
# or: go run ./cmd/api
```

---

## ⚙️ Configuration

All configuration is done via environment variables (loaded from `.env`):

| Variable | Description | Default |
|---|---|---|
| `SERVER_PORT` | HTTP server port | `8080` |
| `ENVIRONMENT` | Runtime env (`local`, `production`) | `production` |
| `LOG_LEVEL` | Log verbosity (`debug`, `info`, `error`) | `debug` |
| `DB_HOST` | PostgreSQL host | `localhost` |
| `DB_PORT` | PostgreSQL port | `5432` |
| `DB_USER` | Database username | `postgres` |
| `DB_PASSWORD` | Database password | *(required)* |
| `DB_NAME` | Database name | `postgres` |
| `DB_SSLMODE` | PostgreSQL SSL mode (`disable`, `require`) | `disable` |
| `TELEGRAM_BOT_TOKEN` | Bot token for AI subscription reminders | *(optional)* |
| `TELEGRAM_CHAT_ID` | Numeric Telegram destination ID | *(optional)* |

---

## 🔌 API Reference

Base URL: `/api/v1`

### Tasks

| Method | Endpoint | Description |
|---|---|---|
| `GET` | `/tasks` | List all tasks |
| `POST` | `/tasks` | Create a new task |
| `GET` | `/tasks/:id` | Get task by ID |
| `PUT` | `/tasks/:id` | Update a task |
| `DELETE` | `/tasks/:id` | Delete a task |
| `POST` | `/tasks/:id/active` | Toggle task enabled/disabled |

### Slack Channels

| Method | Endpoint | Description |
|---|---|---|
| `GET` | `/slacks` | List Slack integrations |
| `POST` | `/slacks` | Register a Slack webhook |
| `GET` | `/slacks/:id` | Get Slack channel by ID |

---

## 🏗️ Build

```bash
# Build native binary
make build            # Output: bin/cronjob

# Cross-compile for all platforms
make build-all        # Output: bin/cronjob-<os>-<arch>

# Build & tag Docker image
make docker-build

# View all available targets
make help
```

---

## 🔁 CI / CD

| Workflow | Trigger | What it does |
|---|---|---|
| **CI** (`ci.yml`) | Push / PR → `main` | `go vet`, `golangci-lint`, `go test -race` |
| **Docker** (`docker.yml`) | Push → `main`, semver tag | Build & push image to `ghcr.io` |
| **Release** (`release.yml`) | Push tag `v*.*.*` | Build cross-platform binaries, create GitHub Release |

Dependency updates are automated via [Dependabot](.github/dependabot.yml) for Go modules, GitHub Actions, and Docker base images.

---

## 📂 Project Structure

```text
.
├── .github/
│   ├── workflows/         # CI/CD pipelines (ci, docker, release)
│   └── ISSUE_TEMPLATE/    # Bug report & feature request templates
├── cmd/api/               # Application entry point (main.go)
├── configs/               # Environment config loading
├── internal/
│   ├── dto/               # Data Transfer Objects
│   ├── handler/           # HTTP handlers (Gin)
│   ├── model/             # GORM database models
│   ├── repository/        # Database layer
│   ├── routing/           # Route registration
│   ├── service/           # Business logic & cron management
│   ├── startup/           # Server initialization
│   └── web/               # View-specific logic
├── pkg/
│   ├── db/postgres/       # Database connection & helpers
│   └── logger/            # Logrus logger setup
├── views/                 # Server-side templates
├── Dockerfile             # Multi-stage Docker build
├── docker-compose.yml     # Local dev compose (app + db)
├── Makefile               # Build, test, lint, docker targets
└── .env.template          # Environment variable template
```

---

## 📝 License

Distributed under the **MIT License**. See [LICENSE](LICENSE) for details.
