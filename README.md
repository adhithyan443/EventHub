# EventHub

EventHub is a full-stack event management, ticketing, and seat-reservation platform supporting **Customers**, **Organizers**, and **Platform Administrators**. Built with a **Go (Gin + GORM + PostgreSQL)** Clean Architecture backend and a **React 19 + Vite + Tailwind CSS + Zustand** frontend, it covers event discovery, interactive seat selection, time-bound seat reservations, Razorpay payments and refunds, QR-coded PDF tickets, double-entry financial ledger accounting, organizer settlements, and reporting.

---

## Table of Contents

- [Key Features](#key-features)
- [User Roles](#user-roles)
- [Technology Stack](#technology-stack)
- [System Architecture](#system-architecture)
- [Architecture Diagrams](#architecture-diagrams)
- [Project Structure](#project-structure)
- [Database Overview](#database-overview)
- [API Overview](#api-overview)
- [Application Screenshots](#application-screenshots)
- [Prerequisites](#prerequisites)
- [Installation and Setup](#installation-and-setup)
- [Environment Configuration](#environment-configuration)
- [Running the Application](#running-the-application)
- [Testing Instructions](#testing-instructions)
- [API Documentation](#api-documentation)
- [Security Considerations](#security-considerations)
- [Current Development Status](#current-development-status)
- [Future Improvements](#future-improvements)
- [Contributing](#contributing)
- [License](#license)

---

## Key Features

- **Authentication & Account Security:** Email/password registration with OTP verification, JWT access/refresh token rotation, Google OAuth 2.0 login, password reset via email token, profile management, and OTP-verified email change requests.
- **Event Discovery & Ticketing:** Public event search and filtering (by keyword, category, city, date, and price), physical/hybrid/online event types, General Admission (`GENERAL`) and Reserved Seating (`SEATED`) modes.
- **Seat Reservation & Checkout:** Transactional 10-minute seat/ticket holds (`FindByIDForUpdate` row locking), configurable platform fee and tax calculation, and automatic expiry via background worker.
- **Payments, Invoices & Refunds:** Razorpay order creation, cryptographic signature and webhook verification (`razorpay_webhook_events` idempotency), PDF ticket & invoice generation (`gofpdf`), and policy-based booking/event cancellation refunds with automated reconciliation.
- **QR Code Ticketing & Check-In:** HMAC-signed QR codes (`go-qrcode`) for tickets/bookings and organizer check-in via camera QR scanner (`html5-qrcode`) or manual booking lookup.
- **Financial Ledger & Settlements:** Seeded 8-account double-entry chart of accounts (`finance_accounts`, `finance_journals`, `finance_ledger_entries`), organizer balance tracking, and admin-approved settlement payouts.
- **Reporting & Exports:** Admin and organizer revenue, booking, refund, and event performance reports with CSV export.

---

## User Roles

| Role | Capabilities |
|---|---|
| **Customer (`CUSTOMER`)** | Browse/search published events, view seat layouts, reserve seats/tickets, complete Razorpay checkout, view bookings, download QR tickets & PDF invoices, access online event meeting links (when eligible), cancel bookings per event policy, and apply to become an organizer. |
| **Organizer (`ORGANIZER`)** | Submit organizer onboarding application (business info, documents, encrypted bank details), manage organization profile/logo, create/edit/publish/cancel events, configure ticket types and interactive seat layouts, scan/check in attendee tickets, view bookings/attendees/payments/reports, and request settlements. |
| **Admin (`ADMIN`)** | Monitor platform analytics dashboard and system logs, approve/reject organizer applications, block/unblock users, manage categories and events, configure immediate/scheduled platform fee & tax rules, inspect double-entry financial journals, approve/reject/retry settlements, and export platform reports. |

---

## Technology Stack

### Backend
| Technology | Version / Package | Purpose |
|---|---|---|
| **Go** | `1.26` | Core backend language |
| **Gin** | `github.com/gin-gonic/gin v1.12.0` | HTTP router & middleware |
| **GORM + PostgreSQL** | `gorm.io/gorm v1.31.2`, `gorm.io/driver/postgres v1.6.2` | ORM & PostgreSQL persistence |
| **golang-migrate** | `github.com/golang-migrate/migrate/v4 v4.20.1` | SQL schema migrations |
| **JWT** | `github.com/golang-jwt/jwt/v5 v5.3.1` | Access token signing/validation |
| **Razorpay Go SDK** | `github.com/razorpay/razorpay-go v1.4.1` | Payments, orders, and refunds |
| **AWS SDK Go v2 (S3)** | `github.com/aws/aws-sdk-go-v2/service/s3 v1.113.0` | Banner, logo, avatar, and document storage |
| **go-qrcode & gofpdf** | `go-qrcode`, `gofpdf v1.16.2` | QR code generation & PDF tickets/invoices |
| **shopspring/decimal** | `github.com/shopspring/decimal v1.6.0` | Exact monetary calculations |
| **OAuth2 & Crypto** | `golang.org/x/oauth2 v0.36.0`, `golang.org/x/crypto v0.55.0` | Google OAuth & password hashing |
| **Testify** | `github.com/stretchr/testify v1.11.1` | Unit & integration test assertions |

### Frontend
| Technology | Version / Package | Purpose |
|---|---|---|
| **React** | `19.2.8` | UI component library |
| **Vite** | `8.2.0` (`@vitejs/plugin-react ^6.0.4`) | Dev server & production bundler |
| **React Router DOM** | `7.18.2` | Client-side routing & role guards |
| **Zustand** | `5.0.15` | Auth, organizer, and event creation state |
| **Tailwind CSS** | `4.3.3` (`@tailwindcss/vite`) | Utility-first styling |
| **Axios** | `1.20.0` | HTTP client with token refresh interceptor |
| **html5-qrcode** | `2.3.8` | Browser QR ticket scanner for organizers |
| **@googlemaps/js-api-loader** | `2.1.1` | Venue map integration |
| **react-toastify** | `11.2.0` | Toast notifications |
| **ESLint** | `10.8.0` | Frontend linting |

---

## System Architecture

### Backend (Clean Architecture)
- **`internal/domain`:** Core business entities, error definitions, lifecycle rules, finance ledger models, and repository/usecase interfaces.
- **`internal/usecase`:** Application business logic organized by module (`auth`, `booking`, `category`, `checkout`, `events`, `finance`, `invoice`, `organizer`, `payment`, `pricingtax`, `profile`, `refund`, `report`, `reservation`, `settlement`, `system_monitoring`, `ticket`, `user`). Uses `domain.TransactionManager` for atomic multi-repository transactions.
- **`internal/repository`:** GORM PostgreSQL implementations and database models (`internal/repository/models`), including row-level locking (`FindByIDForUpdate`).
- **`internal/delivery/http`:** Gin handlers (`handler/`) and middleware (`middleware/` for Request ID, `slog` HTTP logging, panic recovery, centralized error mapping, CORS, IP rate limiting, JWT auth, active-user check, and RBAC).
- **`internal/service`:** Infrastructure adapters for SMTP email, AES encryption (bank details), Google OAuth, payout gateway, and AWS S3 presigned storage.
- **`internal/worker`:** Background goroutines with graceful shutdown via `signal.NotifyContext` and `DispatchTracker`:
  - `ReservationExpiryWorker`: Expires unpaid seat/ticket holds on a scheduled interval.
  - `RefundReconciliationWorker`: Reconciles pending/processing refunds with Razorpay.

### Frontend
- **`src/routes/AppRoutes.jsx` & `ProtectedRoute.jsx`:** Role-based routing for Public/Customer, Organizer (`/organizer/*`), and Admin (`/admin/*`) portals.
- **`src/store/`:** Zustand stores (`authStore.js`, `organizerStore.js`, `eventCreationStore.js`) with cross-tab session sync (`hooks/useSessionSync.js`).
- **`src/api/`:** Modular Axios API wrappers backed by `api/client.js` (automatic 401 token refresh queue).

---

## Architecture Diagrams

### High-Level System Architecture

```mermaid
flowchart LR
    Client["React 19 SPA (Vite + Zustand)"] -->|HTTP / REST JSON| API["Go Gin API Server (:8080)"]
    API --> MW["Middleware (CORS, RequestID, slog, Auth, RBAC, RateLimit)"]
    MW --> Handlers["HTTP Handlers"]
    Handlers --> Usecases["Usecase Layer (Clean Architecture)"]
    Usecases --> Repos["GORM Repositories"]
    Repos --> PG[("PostgreSQL 14 (42 Tables)")]
    Usecases --> S3["AWS S3 (Assets & Docs)"]
    Usecases --> SMTP["SMTP Email (OTP & Receipts)"]
    Usecases --> RZP["Razorpay Gateway"]
    Usecases --> Google["Google OAuth 2.0"]
    Workers["Background Workers (Reservation Expiry, Refund Reconciliation)"] --> Usecases
```

### Booking, Payment & Ticketing Flow

```mermaid
sequenceDiagram
    participant C as Customer UI
    participant API as Go Backend
    participant DB as PostgreSQL
    participant RZP as Razorpay

    C->>API: POST /api/v1/events/:eventId/reservations
    API->>DB: Lock event/seats (FOR UPDATE) & create 10m hold
    API-->>C: Reservation ID + expiry
    C->>API: POST /api/v1/bookings/checkout
    API->>DB: Compute subtotal, platform fee & tax -> create checkout
    C->>API: POST /api/v1/payments
    API->>RZP: Create Razorpay Order
    RZP-->>C: Checkout Modal
    C->>API: POST /api/v1/payments/verify (or Webhook)
    API->>DB: Confirm Booking, issue QR Tickets, Invoice & Ledger Journals
    API-->>C: Confirmed Booking + Tickets
```

---

## Project Structure

```text
EventHub/
├── .env                          # Local environment configuration (not committed)
├── .gitignore
├── backend/
│   ├── main.go                   # Application entrypoint, DI wiring, workers & graceful shutdown
│   ├── router.go                 # /api/v1 route registration & middleware groups
│   ├── go.mod / go.sum
│   ├── config/                   # Environment loading & validation
│   ├── migrations/               # 21 versioned up/down SQL migrations (000001..000021)
│   └── internal/
│       ├── database/             # PostgreSQL connection, auto-migration & seeders
│       ├── delivery/http/        # Gin handlers & middleware
│       ├── domain/               # Core entities, interfaces & domain errors
│       ├── errors/               # Typed application errors
│       ├── logger/               # Structured JSON slog logger
│       ├── repository/           # GORM repositories & DB models
│       ├── service/              # Email, Encryption, Google OAuth, Payout, S3 Storage
│       ├── token/                # JWT generation & validation
│       ├── usecase/              # Business logic modules
│       └── worker/               # Reservation expiry & refund reconciliation workers
└── frontend/
    ├── package.json
    ├── vite.config.js
    ├── eslint.config.js
    └── src/
        ├── api/                  # Axios client & domain API modules
        ├── assets/               # Static images & icons
        ├── components/           # Admin, Auth, Layout, Organizer, Profile, Reports, UI
        ├── constants/            # Event constants
        ├── hooks/                # Session synchronization hook
        ├── pages/                # Admin, Auth, Bookings, Events, Organizer, Profile, Venue
        ├── routes/               # AppRoutes.jsx
        ├── store/                # Zustand stores
        └── utils/                # Validation, formatting, lifecycle, cancellation & toast helpers
```

---

## Database Overview

- **Engine:** PostgreSQL (42 tables managed via 21 paired SQL migrations in `backend/migrations/`).
- **Core Table Groups:**
  - **Identity & Auth:** `users`, `pending_registrations`, `refresh_tokens`, `password_reset_tokens`, `email_change_requests`
  - **Organizers:** `organizers`, `organizer_applications`, `organizer_profiles`, `organizer_addresses`, `organizer_bank_accounts`
  - **Events & Seating:** `categories`, `venues`, `events`, `event_schedules`, `event_settings`, `event_contacts`, `event_cancellations`, `ticket_types`, `seat_layouts`, `seat_columns`, `seat_sections`, `seat_rows`, `seats`
  - **Reservations, Bookings & Ticketing:** `seat_reservations`, `seat_reservation_items`, `checkouts`, `bookings`, `booking_items`, `tickets`, `ticket_scans`, `invoices`, `invoice_items`
  - **Payments, Refunds & Finance:** `payments`, `razorpay_webhook_events`, `refunds`, `pricing_tax_configurations`, `settlements`, `finance_accounts`, `finance_journals`, `finance_ledger_entries`, `finance_idempotency_keys`
- **Startup Seeding (`internal/database/seed.go`):** Automatically seeds default event categories and the 8 standard INR chart-of-accounts (`Razorpay Clearing`, `Operating Bank`, `Organizer Payable`, `Customer Refund Payable`, `Tax Payable`, `Retained Earnings`, `Platform Fee Revenue`, `Payment Gateway Expense`).

---

## API Overview

All API endpoints are served under `/api/v1` (plus `/health` and `/api/v1/health`):

| Group | Base Path | Key Operations |
|---|---|---|
| **Auth** | `/api/v1/auth` | Register, OTP verify/resend, Login, Refresh token, Logout, Forgot/Reset password, Google OAuth, `/me` |
| **Public Discovery** | `/api/v1/events`, `/categories`, `/pricing/active` | List/search published events, event details, public seat layout, active categories, active fee/tax config |
| **Reservations & Checkout** | `/api/v1/events/:eventId/reservations`, `/bookings/reserve`, `/bookings/checkout` | Create/cancel temporary ticket or seat holds, create checkout summary |
| **Payments** | `/api/v1/payments` | Create Razorpay order, verify payment, Razorpay HMAC webhook (`/webhook`) |
| **Bookings & Tickets** | `/api/v1/bookings`, `/api/v1/tickets` | List/view bookings & tickets, QR codes, PDF ticket & invoice downloads, meeting link access, booking cancellation & refund retry |
| **Profile** | `/api/v1/profile` | View/update profile, update password, OTP-verified email change, avatar upload/remove |
| **Organizer** | `/api/v1/organizers` | Submit/view application, profile/logo CRUD, event & seat-layout CRUD/publish/cancel, check-in, bookings, attendees (CSV export), payments, settlements, reports |
| **Admin** | `/api/v1/admin` | Dashboard analytics, user block/unblock, organizer & application approvals, category/event/booking/payment/settlement management, ledger journals, pricing/tax config, system logs, CSV reports |

---

## Application Screenshots

> No checked-in screenshot assets exist in the repository. Add UI screenshots to a `docs/screenshots/` directory when ready to display them here.

---

## Prerequisites

- **Go** `1.26` or higher
- **Node.js** `20+` and **npm**
- **PostgreSQL** `14+`
- External service accounts for full integration: **Google OAuth 2.0**, **AWS S3**, **Razorpay (Test/Live)**, and **SMTP** (e.g., Gmail App Password)

---

## Installation and Setup

1. **Clone the repository:**
   ```bash
   git clone <repository-url>
   cd EventHub
   ```

2. **Create the PostgreSQL database:**
   ```sql
   CREATE DATABASE eventhub;
   ```
   *(Migrations and seed data run automatically when the backend starts.)*

3. **Install backend dependencies:**
   ```bash
   cd backend
   go mod download
   ```

4. **Install frontend dependencies:**
   ```bash
   cd ../frontend
   npm install
   ```

---

## Environment Configuration

The backend loads `.env` from the repository root (`../.env` relative to `backend/`), and Vite reads `VITE_*` variables from the root or `frontend/.env`. Create a `.env` file with the following variables (never commit real secrets):

| Variable | Required | Default | Description |
|---|---|---|---|
| `DATABASE_URL` | Yes | — | PostgreSQL connection string |
| `JWT_SECRET` | Yes | — | Secret key for signing JWT access tokens |
| `ENCRYPTION_KEY` | Yes | — | 32-byte key for encrypting organizer bank details |
| `QR_SECRET` | Yes | — | Secret for HMAC-signed ticket QR codes |
| `SERVER_PORT` | No | `8080` | HTTP server port |
| `APP_ENV` | No | `development` | Application environment |
| `APP_TIMEZONE` | No | `Asia/Kolkata` | Default event timezone |
| `FRONTEND_URL` | No | `http://localhost:5173` | Allowed frontend origin / OAuth redirect base |
| `RECEIPT_ISSUER_NAME` | No | `EventHub Bookings` | Issuer name on generated PDF invoices |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM` | Yes | — | SMTP credentials for OTP & transactional emails |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL` | Yes | — | Google OAuth 2.0 credentials |
| `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_REGION`, `AWS_S3_BUCKET` | Yes | — | AWS S3 bucket for media & document uploads |
| `RAZORPAY_KEY_ID`, `RAZORPAY_KEY_SECRET`, `RAZORPAY_WEBHOOK_SECRET` | Yes | — | Razorpay API & webhook verification keys |
| `VITE_API_BASE_URL` | Yes (Frontend) | — | Backend base URL (e.g., `http://localhost:8080/api/v1`) |
| `VITE_GOOGLE_MAPS_API_KEY` | Optional (Frontend) | — | Google Maps JavaScript API key for venue maps |

---

## Running the Application

Start the backend and frontend in separate terminals:

```bash
# Terminal 1: Backend (runs migrations, seeds data, starts API & workers on :8080)
cd backend
go run .
```

```bash
# Terminal 2: Frontend (starts Vite dev server on :5173)
cd frontend
npm run dev
```

Access the application at `http://localhost:5173` and the API health check at `http://localhost:8080/health`.

---

## Testing Instructions

### Backend Tests
```bash
cd backend
go test ./...
```

### Frontend Unit Tests & Linting
```bash
cd frontend
npm test
npm run lint
```

---

## API Documentation

A standalone OpenAPI/Swagger specification is not currently included in the repository. Refer to `backend/router.go` and `backend/internal/delivery/http/handler/` for the exact request/response schemas.

---

## Security Considerations

- **Role & Ownership Enforcement:** Admin routes require `ADMIN` role middleware. Customer booking/ticket endpoints validate `UserID` ownership against IDOR.
- **Data Protection:** Organizer bank details are encrypted at rest (`internal/service/encryption`), S3 assets use time-limited presigned URLs, and Razorpay webhooks are verified via HMAC signature.
- **Known Security Items to Address:**
  - `AuthHandler.GoogleCallback` currently passes `access_token` and `refresh_token` in redirect URL query parameters.
  - `router.go` has `middleware.RequireRole("ORGANIZER")` commented out on the parent `/api/v1/organizers` group (individual sub-groups and usecases enforce organizer status, but splitting customer application routes from organizer-only routes is recommended).
  - `Logout` revokes refresh tokens in PostgreSQL; stateless 15-minute access tokens remain valid until expiration.

---

## Current Development Status

| Area | Status | Notes |
|---|---|---|
| **Core Backend & Database** | **Implemented** | 42 tables, 21 migrations, Clean Architecture layers, structured `slog` logging, graceful shutdown. |
| **Customer Flows (Discovery, Booking, Tickets, Invoices)** | **Implemented** | Live discovery/seat-map UI verified; authenticated Razorpay E2E not verified without test credentials. |
| **Organizer Portal** | **Implemented (with placeholder route)** | Event creation, seat builder, scanner, bookings, reports, settlements implemented; `/organizer/settings` currently renders `OrganizerPlaceholderPage`. |
| **Admin Console** | **Implemented** | Dashboard, users, organizers, categories, events, ledger, pricing/tax, settlements, reports implemented. |
| **Automated Test Coverage** | **Partial** | 284 frontend unit tests pass; 14 backend packages have passing tests, while 15 backend packages (`auth`, `refund`, `finance`, `admin_ledger`, `admin_dashboard`, `pricingtax`, `user`, `worker`, etc.) currently have no test files. Frontend ESLint currently reports 31 errors and 7 warnings. |

---

## Future Improvements

- Replace OAuth URL query token delivery with a one-time code exchange or `HttpOnly` cookies.
- Add unit and integration test coverage for `auth`, `refund`, `finance`, `admin_ledger`, `pricingtax`, and `worker` packages.
- Resolve remaining frontend ESLint errors (`react-hooks/set-state-in-effect` and `no-unused-vars`) and standardize `PublicEvent` JSON `snake_case` tags.
- Implement `/organizer/settings` and add a `.env.example` template and OpenAPI/Swagger specification.

---

## Contributing

1. Fork or branch from `develop`.
2. Create a feature branch (`git checkout -b feature/your-feature`).
3. Ensure `go test ./...` and `npm test` pass before opening a pull request.

---

## License

No `LICENSE` file is currently present in the repository. Add a license (e.g., MIT) before public distribution.
