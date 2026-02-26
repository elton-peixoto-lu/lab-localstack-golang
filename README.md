# Lab: LocalStack + Go + API Gateway + Lambda Authorizer + Keycloak

[![Go](https://img.shields.io/badge/Go-1.21%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker)](https://www.docker.com/)
[![LocalStack](https://img.shields.io/badge/LocalStack-Free%20tier-5C2D91)](https://localstack.cloud/)
[![Keycloak](https://img.shields.io/badge/Keycloak-OIDC%20IdP-CC0000)](https://www.keycloak.org/)

Platform lab: API Gateway with JWT authorization via Lambda authorizer, Keycloak as IdP, and LocalStack for local AWS (Lambda, IAM). Includes a custom Go gateway (HTTP + WebSocket) that delegates auth to the Lambda when LocalStack’s API Gateway does not invoke authorizers correctly on the free tier.

> **Learning environment only.** Passwords, tokens and other credentials appear in examples and scripts for didactic purposes. **Do not use these practices in production.** Consult the official documentation of each technology (Keycloak, AWS, OIDC/OAuth2) for security and best practices (e.g. secrets management, token handling, least privilege).

> **Commands:** Most examples in this README are in **PowerShell** for ergonomics during development on Windows. Equivalent bash/curl commands exist where relevant.

---

## Architecture

![Architecture diagram](https://mermaid.ink/svg/Zmxvd2NoYXJ0IExSCiAgICBzdWJncmFwaCBDbGllbnQKICAgICAgICBDW0NsaWVudF0KICAgIGVuZAogICAgc3ViZ3JhcGggQXV0aAogICAgICAgIEtbS2V5Y2xvYWsgOjgwODBdCiAgICBlbmQKICAgIHN1YmdyYXBoIEVudHJ5CiAgICAgICAgR1tHYXRld2F5IDo4MDkwXQogICAgZW5kCiAgICBzdWJncmFwaCBMb2NhbFN0YWNrCiAgICAgICAgTFtMYW1iZGEgQXV0aG9yaXplcl0KICAgIGVuZAogICAgc3ViZ3JhcGggQmFja2VuZAogICAgICAgIEJbQmFja2VuZCA6ODA4MV0KICAgIGVuZAoKICAgIEMgLS0-fCIxLiBHZXQgSldUInwgSwogICAgQyAtLT58IjIuIFJlcXVlc3QgKyBCZWFyZXIifCBHCiAgICBHIC0tPnwiMy4gSW52b2tlIGF1dGhvcml6ZXIifCBMCiAgICBMIC0tPnwiNC4gVmFsaWRhdGUgKEpXS1MpInwgSwogICAgTCAtLT58IkFsbG93L0RlbnkifCBHCiAgICBHIC0tPnwiNS4gUHJveHkgaWYgQWxsb3cifCBCCiAgICBCIC0tPnwiUmVzcG9uc2UifCBHCiAgICBHIC0tPnwiUmVzcG9uc2UifCBD)

<details>
<summary>Diagram source (Mermaid)</summary>

```mermaid
flowchart LR
    subgraph Client
        C[Client]
    end
    subgraph Auth
        K[Keycloak :8080]
    end
    subgraph Entry
        G[Gateway :8090]
    end
    subgraph LocalStack
        L[Lambda Authorizer]
    end
    subgraph Backend
        B[Backend :8081]
    end

    C -->|"1. Get JWT"| K
    C -->|"2. Request + Bearer"| G
    G -->|"3. Invoke authorizer"| L
    L -->|"4. Validate (JWKS)"| K
    L -->|"Allow/Deny"| G
    G -->|"5. Proxy if Allow"| B
    B -->|"Response"| G
    G -->|"Response"| C
```

</details>

**Request flow:** Client gets a JWT from Keycloak → sends request with `Authorization: Bearer <token>` to the Gateway → Gateway invokes the Lambda authorizer in LocalStack → Lambda validates the JWT (JWKS, issuer, expiry) and returns an IAM policy (Allow/Deny) → Gateway proxies to the Backend only on Allow; otherwise returns 401. WebSocket (`/ws`) follows the same auth flow (token in header, query, or `Sec-WebSocket-Protocol`).

---

## Components

| Component | Description |
|-----------|-------------|
| **LocalStack** | Lambda, IAM, API Gateway (free tier). Lambda authorizer runs here. |
| **Keycloak** | OIDC IdP. Realm `lab-realm`, client `lab-api-client`. Issues JWTs. |
| **Lambda Authorizer** (Go) | Validates JWT via Keycloak JWKS (signature, issuer, expiry). Returns IAM Allow/Deny. |
| **Gateway** (Go) | HTTP + WebSocket entry point on port 8090. Proxies to backend; delegates auth to Lambda. |
| **Backend** (Go) | Microservice on port 8081. HTTP and WebSocket `/ws` (echo). |

---

## Prerequisites

- Docker and Docker Compose  
- Go 1.21+ (for Lambda and client builds)  
- (Optional) AWS CLI or [awslocal](https://github.com/localstack/awscli-local)

---

## Quick start

### 1. Start infrastructure

```bash
cp .env.example .env
docker compose up -d localstack keycloak backend
```

Wait until LocalStack and Keycloak are healthy (~30–60 s).

### 2. Configure Keycloak

1. Open **http://localhost:8080**  
2. Login: `admin` / `admin`  
3. **Create realm** → **Import** → select `keycloak/realm-lab.json` (or create realm with client `lab-api-client` and user `dev` / `dev123`)

### 3. Build Lambda authorizer

**Linux/macOS:**

```bash
cd lambda-authorizer && make zip && cd ..
```

**Windows (PowerShell):**

```powershell
cd lambda-authorizer; .\build.ps1; cd ..
```

This produces `lambda-authorizer/dist/function.zip`.

### 4. Provision LocalStack (init)

```bash
docker compose --profile init up init
```

### 5. Start the gateway

```bash
docker compose up -d gateway
```

### 6. Run tests

**PowerShell:**

```powershell
.\test-gateway.ps1
```

Saves and optional output: run tests and redirect to `test-results\test-run-<timestamp>.txt`:

```powershell
.\test-gateway.ps1 *> test-results\test-run-$(Get-Date -Format 'yyyyMMdd-HHmmss').txt
```

Tests cover: valid token (HTTP 200), invalid token (401), no token (401), WebSocket with token (connect + echo), WebSocket without token (401).

---

## Usage

**Get token (PowerShell):**

```powershell
$r = Invoke-RestMethod -Uri "http://localhost:8080/realms/lab-realm/protocol/openid-connect/token" `
  -Method POST -Body @{ grant_type="password"; client_id="lab-api-client"; username="dev"; password="dev123" } `
  -ContentType "application/x-www-form-urlencoded"
$TOKEN = $r.access_token
```

**HTTP request via gateway:**

```powershell
Invoke-RestMethod -Uri "http://localhost:8090/" -Headers @{ "Authorization" = "Bearer $TOKEN" }
```

**WebSocket (Go client):**

```bash
cd cmd/client
go build -o client.exe .
.\client.exe ws "" "ws://localhost:8090/ws"
```

---

## Project structure

```
lab-localstack-golang/
├── docker-compose.yml       # localstack, keycloak, init, gateway, backend
├── .env.example
├── keycloak/
│   └── realm-lab.json
├── lambda-authorizer/       # Go Lambda (JWT validation, IAM policy)
│   ├── main.go
│   ├── Makefile / build.ps1
│   └── dist/function.zip
├── scripts/
│   ├── init-localstack.sh   # Provision APIs, Lambda, authorizer
│   └── Dockerfile.init
├── cmd/
│   ├── gateway/             # Gateway API (HTTP + WebSocket, delegates auth to Lambda)
│   ├── backend/             # Backend microservice
│   ├── client/              # Example client (token + HTTP + WebSocket)
│   └── backend-client/      # Backend client
├── test-gateway.ps1         # Automated gateway tests
├── test-api.ps1             # Direct API tests
├── test-invalid.ps1         # Invalid-token tests
└── test-results/            # Optional test run outputs
```

---

## Environment variables

| Variable | Purpose |
|----------|---------|
| `LOCALSTACK_ENDPOINT` | LocalStack URL (e.g. `http://localstack:4566`) |
| `KEYCLOAK_URL` | Keycloak URL (e.g. `http://keycloak:8080`) |
| `KEYCLOAK_REALM` | Realm name (e.g. `lab-realm`) |
| `KEYCLOAK_CLIENT_ID` | Client ID (e.g. `lab-api-client`) |

---

## LocalStack and API Gateway authorizer

The REST API in LocalStack is configured with a custom Lambda authorizer. On the **free tier**, LocalStack may not invoke the authorizer on every request; the backend can be called without auth. For this lab, the **Go gateway** is the recommended entry point: it forwards each request to the Lambda authorizer and only proxies to the backend when the Lambda returns Allow (valid JWT). Thus authorization is always enforced at the gateway layer.

---

## References

- [LocalStack – API Gateway](https://docs.localstack.cloud/aws/services/apigateway/)
- [AWS – Lambda authorizer (API Gateway)](https://docs.aws.amazon.com/apigateway/latest/developerguide/configure-api-gateway-lambda-authorization.html)
- [Keycloak – OpenID Connect](https://www.keycloak.org/docs/latest/securing_apps/#_oidc)
