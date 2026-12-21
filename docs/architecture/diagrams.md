# Architecture & Domain Diagrams — Lumen BI

Created: 2026-12-21 (Phase 0.5). Mermaid; renders on GitHub and most viewers.
These diagrams describe the system as built; where prose differs, the code
and its tests win — file a fix.

## 1. System context

```mermaid
flowchart LR
    subgraph people["People"]
        V["Viewer"]
        A["Analyst / Editor"]
        DA["Data Admin"]
        PA["Platform Admin"]
    end
    subgraph lumen["Lumen BI (self-hosted box)"]
        WEB["web — Caddy\nSPA + /api proxy"]
        API["api — Go\nchi, hexagonal"]
        META[(postgres 18.7\nmetadata)]
        REDIS[(redis 8\ncache + rate limit)]
    end
    CUST[(Customer analytical\nPostgreSQL — read-only)]
    PUBLIC["Anonymous viewer\nof a share link"]

    V & A & DA & PA -->|"browser"| WEB
    PUBLIC -->|"share link"| WEB
    WEB -->|"/api/*"| API
    API --> META
    API --> REDIS
    API -->|"planning gate, READ ONLY,\nbudget, timeouts"| CUST
```

The metadata PostgreSQL and the customer analytical database are separate
security boundaries: separate pools, credentials, timeouts and permissions.
No analytical QuerySpec can reach the metadata store or Redis
(`domain/datasource` network guard, ADR-0015).

## 2. Backend layering (hexagonal; enforced by `internal/arch` tests)

```mermaid
flowchart TD
    CMD["cmd/server\ncomposition root"]
    subgraph ADAPTERS["internal/adapters"]
        HTTPA["http (chi, strict handlers)"]
        PGA["postgres (sqlc)"]
        PGD["pgdriver (analytical connections)"]
        RA["redis (cache, limiter)"]
        CA["crypto (Argon2id, JWT, AES-GCM)"]
    end
    subgraph APP["internal/app (use cases)"]
        SVC["auth · datasource · semantic · metrics · query\n governance · chart · dashboard · share · lineage"]
    end
    subgraph PORTS["internal/ports (interfaces)"]
        P["repositories · driver · executor · cache · crypto"]
    end
    subgraph DOMAIN["internal/domain (pure, stdlib only)"]
        D["auth · authz · datasource(+guard) · semantic(+DSL, joins)\n metrics · querying(spec→plan→compile) · governance\n lineage · charts · dashboard · sharing · settings · audit"]
    end

    CMD --> ADAPTERS
    HTTPA --> SVC
    SVC --> PORTS
    SVC --> DOMAIN
    ADAPTERS --> PORTS
    ADAPTERS --> DOMAIN
    PORTS --> DOMAIN
    DOMAIN -.->|"imports nothing"| D
```

Dependency direction: `domain ← ports ← app ← adapters ← cmd`. The domain
imports nothing outside the standard library.

## 3. Query pipeline — the one gate to customer data

```mermaid
sequenceDiagram
    participant FE as SPA (Explore / Dashboard / Public)
    participant CHI as chi router (strict handler)
    participant QS as QueryService.Plan
    participant GOV as GovernanceService.Resolve
    participant C as Redis cache
    participant EX as Executor (pgdriver)
    participant DB as Customer PostgreSQL

    FE->>CHI: QuerySpec JSON
    CHI->>QS: run / validate / explain / export / share
    QS->>GOV: effective row+column policies (read every query, never cached)
    QS->>QS: Parse → Normalize → Validate → ResolvePrincipal
    QS->>QS: ResolveAuthorization → ResolveSemantic(+fields, metrics)
    QS->>QS: ResolveJoinGraph (unique shortest or explicit, else AMBIGUOUS_JOIN_PATH)
    QS->>QS: BuildLogicalPlan (+policies, restrictions, fan-out guard)
    QS->>QS: ValidateComplexityBudget → OptimizeLogicalPlan
    QS->>C: GET sha256(source | plan hash)
    alt cache hit
        C-->>FE: result (with cache metadata)
    else miss
        QS->>EX: CompiledQuery + limits
        EX->>DB: BEGIN READ ONLY; SET LOCAL timeouts; SELECT ... LIMIT cap+1
        DB-->>EX: rows (truncation detected by cap+1)
        EX-->>QS: typed result
        QS->>C: SET (plan-hash key)
        QS-->>FE: result
    end
    QS->>QS: audit event (spec hash, duration, rows, cache, policy version)
```

The plan hash covers the normalized spec, the semantic version, relative
ranges resolved to their bounds, and the principal's effective policies with
their version — so cache isolation follows the rules, not the role name
(ADR-0016, ADR-0017).

## 4. Domain model (core entities)

```mermaid
erDiagram
    USER {
        text role "enum: admin | editor | viewer (ADR-0013)"
    }
    USER ||--o{ REFRESH_TOKEN : "rotating, hashed"
    USER ||--o{ AUDIT_EVENT : acts-in

    DATASOURCE ||--o{ SCHEMA_SNAPSHOT : "introspection history"
    DATASOURCE ||--o{ SEMANTIC_MODEL : "published layer"
    SCHEMA_SNAPSHOT ||--o{ SEMANTIC_MODEL : "drafted from"

    SEMANTIC_MODEL ||--o{ SEMANTIC_DIMENSION : has
    SEMANTIC_MODEL ||--o{ SEMANTIC_MEASURE : has
    SEMANTIC_MODEL ||--o{ SEMANTIC_JOIN : "graph edges"
    SEMANTIC_MODEL ||--o{ SEMANTIC_VERSION : "immutable on publish"

    METRIC ||--o{ METRIC_DEPENDENCY : "formula refs"
    METRIC }o--|| SEMANTIC_MODEL : "base measures"

    DATASOURCE ||--o{ DATA_POLICY : "row + column rules"
    DATA_POLICY {
        text role "NULL = every non-admin, else editor|viewer"
        uuid user_id "NULL = whole role, else one user"
    }

    SEMANTIC_VERSION ||--o{ CHART : "queries resolve against"
    CHART ||--o{ DASHBOARD_CARD : "placed-in"
    DASHBOARD ||--o{ DASHBOARD_CARD : has
    DASHBOARD ||--o{ SHARE_LINK : "hashed token, revocable"

    LINEAGE_NODE ||--o{ LINEAGE_EDGE : "upstream/downstream"
    LINEAGE_EDGE }o--|| LINEAGE_NODE : targets
```

Ownership and lifecycle: content resources carry `CreatedBy`, `UpdatedBy`,
`OwnerID`, `Visibility`, `Version` and `CreatedAt/UpdatedAt`; published
semantic versions are immutable records; deletion is hard except where
history matters (policies, audit — append-only).

## 5. Lineage graph

```mermaid
flowchart LR
    DS["data source"] --> T["physical table"] --> C["physical column"]
    T --> M["semantic model"]
    C --> DIM["dimension"]
    C --> MEA["measure"]
    M --> DIM
    M --> MEA
    DIM --> CH["chart"]
    MEA --> CH
    MEA --> MET["metric"]
    MET --> MET2["derived metric"]
    MET --> CH
    CH --> DC["dashboard card"]
    DC --> DASH["dashboard"]
```

Edges are written by the writers (publish / save / delete), never inferred
retroactively (ADR-0011); `GET /api/lineage/{kind}/{id}` returns upstream,
downstream and impact.
