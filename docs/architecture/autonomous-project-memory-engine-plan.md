# Multica: Proje Bazlı Otonom Hafıza Sistemi (Autonomous Project Memory Engine) — Mimari ve Uygulama Planı

> **Durum:** Hedef Mimari & Uygulama Planı (KAPI/KAYIT, [`projectorchestration/brain.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go), [`context_compiler.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/context_compiler.go) ve [`autonomous-project-lifecycle-and-sync-plan.md`](file:///Users/caglar/Desktop/Frontend/multica/docs/architecture/autonomous-project-lifecycle-and-sync-plan.md) ile Tam Uyumlu)
> **Kapsam:** Fikir aşamasından bakım aşamasına kadar taşınabilir (Git-backed `.multica/memory/`), modelden bağımsız (LLM-Agnostic), bilgi grafiği + AST + vektör hibrit indeksli, 4 katmanlı (L0–L3) otonom proje hafıza motoru.

---

## 0. Yönetici Özeti ve Derin Modül (Deep Module) Tasarım Felsefesi

Multica'da halihazırda PostgreSQL üzerinde çalışan [`projectorchestration/brain.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go) (`autonomous_project_brain_entry`), [`context_compiler.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/context_compiler.go) (`CompileWorkflowContext`) ve [`impact.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/impact.go) (`AssessMemoryImpact`) güçlü bir veritabanı çekirdeği sunmaktadır. Ancak hafızanın **kara kutu veritabanından çıkıp doğrudan projenin Git reposunda yaşayan, Obsidian/Zettelkasten tarzı bağlantılı (`[[...]]`), taşınabilir ve AST/sembol farkındalıklı bir Bilgi Grafiğine (Knowledge Graph)** dönüşmesi için mimari **5 Derin Modül (Deep Module)** etrafında yeniden kurgulanmıştır:

| # |Modül (Deep Module) | Arayüz (Seam / Interface) | Gizlenen Karmaşıklık (Deep Implementation) |
|---|---|---|---|
| **1** | **`VaultMemoryStore`**<br>([`server/internal/projectbundle/vault.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectbundle/store.go)) | `SyncVault(ctx, projectID, dir) -> VaultSnapshot`<br>`ResolveWikiLinks(noteID, depth) -> SubGraph` | `.multica/memory/` altındaki Markdown dosyalarının YAML frontmatter ayrıştırması, çift yönlü `[[wikilink]]` / backlink indekslemesi, SHA-256 içerik özeti (`multica_digest`) ve PostgreSQL `autonomous_project_brain_entry` ile çift yönlü (DB $\leftrightarrow$ Git Vault) deterministik senkronizasyonu. |
| **2** | **`HybridGraphRetriever`**<br>([`server/internal/projectorchestration/hybrid_retriever.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go)) | `RetrieveJIT(ctx, req) -> TieredMemoryBundle` | 3 yollu Reciprocal Rank Fusion (BM25 + Dense Vector + 1-Hop WikiLink/AST Graph Traversal), L0/L1/L2/L3 katmanlı token bütçeleyici ve Contextual Chunking. |
| **3** | **`IdeaToCodeDistiller`**<br>([`server/internal/projectorchestration/distiller.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/change_model.go)) | `DistillArtifact(ctx, stage, input) -> []VaultNote` | Fikir aşamasındaki ham diyalogları adım adım `REQ-*` (Gereksinim) $\rightarrow$ `ADR-*` (Mimari Karar) $\rightarrow$ `MOD-*` (Modül Sözleşmesi) $\rightarrow$ `TASK-*` (Uygulama Görevi) atomik notlarına damıtan deterministik + ajan destekli boru hattı. |
| **4** | **`BlastRadiusEngine`**<br>([`server/internal/projectorchestration/blast_radius.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/impact.go)) | `ComputeBlastRadius(ctx, changedFiles, changedSymbols) -> ImpactReport` | Tree-sitter AST sembol grafiği + Markdown `[[wikilink]]` komşuluk matrisi üzerinde geçişli kapanış (transitive closure) hesaplayarak etkilenen modülleri, ADR'leri ve aktif görevleri (`affected_node_keys`) tespit eden motor. |
| **5** | **`MemoryLifecycleCompactor`**<br>([`server/internal/projectorchestration/compactor.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go)) | `RunMaintenanceCycle(ctx, projectID, gitHeadSHA) -> CompactionReceipt` | Ebbinghaus + Git Commit mesafesi tabanlı eskime (decay), semantik parmak izi (`semantic_fingerprint`) ile tekilleştirme, `superseded_by` zinciri yönetimi ve kapanan epikleri L3 arşivine (`changelog/epics/`) sıkıştırma. |

---

## 1. Temel Problem Alanlarının Mimari Analizi ve Çözümü

### 1.1 Obsidian / Markdown Graph vs. Codebase Vector Memory Karşılaştırması

#### A. Salt Vektör Araması (Semantic Search) Neden Tek Başına Yetersiz Kalır?
1. **Topolojik ve Nedensel Körlük (Topological Blindness):** Kosinüs benzerliği (`embedding <=> query_vec`), iki metnin kelime dağılımı olarak birbirine benzeyip benzemediğini ölçer; ancak **"A modülü B modülünü import ediyor"** veya **"ADR-0004, ADR-0002'yi geçersiz kıldı (`supersedes`)"** gibi yönlü nedensellik ve bağımlılık ilişkilerini göremez.
2. **Eskimiş Karar Halüsinasyonu (Temporal & Authority Амnesia):** İki ay önce alınan ve sonradan iptal edilen bir mimari karar (`"Auth için JWT localStorage'da tutulacak"`), yeni bir görevde `"Auth token depolama"` sorgusu yapıldığında yüksek semantik benzerlik skoruyla geri döner. Salt vektör araması, kararın yürürlükte (`current`) mi yoksa geçersiz (`superseded`) mi olduğunu ayırt edemez.
3. **Sembol Kesinliği Eksikliği (Lexical & AST Precision Loss):** Kod tabanındaki `parseUUIDOrBadRequest` veya `X-Workspace-ID` gibi tam sembol/başlık eşleşmelerinde yoğun (dense) vektörler gürültü üretir; küçük bir yardımcı fonksiyon ile ana mimari kontrat aynı vektör uzayında birbirine karışır.
4. **Bağlam Parçalanması (Chunk Fragmentation):** Klasik RAG sistemleri dökümanları 500 token'lık kör parçalara (fixed-size chunks) böler. Bir parçanın başındaki koşul (`"Yalnızca mobil istemcide geçerlidir"`) koptuğunda, ajan o kuralı backend'e uygulayarak mimariyi bozar.

#### B. Hibrit Üçlü Mimari: Markdown Graph (Zettelkasten) + Vektör + AST Kod Analizi Nasıl Birleştirilir?

Multica Hafıza Motoru, her bilgi düğümünü **üç boyutlu bir indeks** olarak ele alır:

```mermaid
flowchart TB
    subgraph Vault[".multica/memory/ (Git-Backed Markdown Vault)"]
        N1["00-invariants/L0-contract.md"]
        N2["01-decisions/ADR-0004-session-cookie.md"]
        N3["02-modules/MOD-auth-handler.md"]
        N4["03-domain/DOM-workspace-isolation.md"]
    end

    subgraph AST["Codebase AST & Sembol Grafiği (Tree-sitter)"]
        S1["server/internal/handler/auth.go#RequireSession"]
        S2["packages/core/api/client.ts#fetchWithWorkspace"]
    end

    subgraph Index["Yerel Hibrit İndeks (.multica/index/memory.sqlite + PG Brain)"]
        BM25["1. Lexical Index (FTS5 / PG tsvector)<br/>Tam sembol, ID ve anahtar kelime eşleşmesi"]
        VEC["2. Semantic Index (sqlite-vec / pgvector)<br/>Kavramsal ve niyet bazlı benzerlik"]
        KG["3. Graph Edge Table (edges)<br/>[[wikilinks]], supersedes, governs_file, calls_symbol"]
    end

    N2 -- "[[MOD-auth-handler]] (rel: governs)" --> N3
    N3 -- "code_refs: auth.go#RequireSession" --> S1
    S2 -- "AST Call/Contract" --> S1
    Vault --> Index
    AST --> Index
```

**Birleştirme (Fusion) Algoritması:**
1. **Tohumlama (Seed Retrieval):** Görev sorgusu için aynı anda hem **BM25 (Lexical)** hem de **Dense Vector (Semantic)** araması çalıştırılır ve **Reciprocal Rank Fusion (RRF, $k=60$)** ile ilk $K$ aday düğüm bulunur.
2. **AST Çapraz Eşleme (AST Anchoring):** Görevin hedeflediği kod dosyaları (`target_files`) veya semboller (`code_refs`), grafik tablosundaki `governs_file` ve `defines_symbol` kenarları (edges) üzerinden doğrudan ilgili `MOD-*` ve `ADR-*` notlarını **benzerlik skorundan bağımsız olarak (%100 kesinlikle)** aday havuzuna ekler.
3. **1-Hop Bilgi Grafiği Yayılımı (Spreading Activation):** Bulunan tohum düğümlerin içindeki `[[wikilink]]` ve frontmatter `relations` bağlantıları (`depends_on`, `constrained_by`, `supersedes`) üzerinden 1 adım (1-hop) komşular gezilir; ebeveyn kısıtlar (`CON-*`) otomatik olarak bağlama dahil edilir.

---

### 1.2 Fikir Aşamasından Kod Aşamasına Bilgi Dönüşümü (Distillation Pipeline)

Ön projelendirmede (Scoping) konuşulan soyut bir kullanıcı fikrinin, geliştirici ajanın halüsinasyon görmeden kodlayabileceği atomik teknik kısıtlara dönüşmesi **4 Aşamalı Damıtma Boru Hattı (`IdeaToCodeDistiller`)** ile gerçekleşir:

```mermaid
flowchart LR
    A["1. Ham Fikir & Keşif Diyaloğu<br/>(Scoping Oturumu)"] -->|Sentez & Gate-1| B["2. Gereksinim & Kısıt Atomları<br/>(REQ-* & CON-* Notları)"]
    B -->|Mimari Tasarım| C["3. Karar & Modül Sözleşmeleri<br/>(ADR-* & MOD-* Notları)"]
    C -->|DAG Planlama & Gate-3| D["4. Görev Çalışma Paketi<br/>(L1 Working Context + AST Pin)"]
```

| Aşama | Girdi (Soyut) | Damıtma İşlemi (`Distiller` Kuralı) | Çıktı (Somut Hafıza Düğümü & Kod Referansı) |
|---|---|---|---|
| **1. Keşif $\rightarrow$ Sözleşme** | *"Kullanıcılar ekip arkadaşlarını davet edebilsin ama dışarıdan kimse linkle direkt giremesin."* | Sohbet logları **asla** hafızaya ham olarak kaydedilmez. `ScopingEngine`, onaylanan PRD'den atomik gereksinim ve kısıt düğümleri üretir. | - `.multica/memory/00-invariants/CON-002-invite-only.md` (`type: constraint`, `tier: L0`)<br>- `.multica/memory/01-requirements/REQ-005-member-invitation.md` |
| **2. Sözleşme $\rightarrow$ Mimari** | `REQ-005` + `CON-002` | Architect / Project Leader ajanı, gereksinimi mevcut repo yapısıyla eşleştirerek veri modeli ve API kararını ADR notuna dönüştürür. | - `.multica/memory/02-decisions/ADR-0007-token-hashed-invites.md`<br>  - Bağlantı: `implements: ["[[REQ-005-member-invitation]]"]`<br>  - Kısıt: *"SHA-256 hashlenmiş tek kullanımlık token; FK kullanılmaz ([[CON-001-no-db-fk]])."* |
| **3. Mimari $\rightarrow$ Modül Kontratı** | `ADR-0007` | Kararın hangi paket/dosya sınırlarında (seam) uygulanacağı ve hangi arayüzü (interface) dışarı açacağı `MOD-*` notuna işlenir. | - `.multica/memory/03-modules/MOD-workspace-invite.md`<br>  - `governs_globs: ["server/internal/handler/invite*.go", "packages/core/workspace/**"]`<br>  - `public_seam: "CreateInviteTx(ctx, tx, wsID, email) -> InviteReceipt"` |
| **4. Modül $\rightarrow$ Geliştirici Ajan (JIT)** | `TASK-014` (*"Backend davet endpoint'ini yaz"*) | `CompileWorkflowContext`, göreve yalnızca `L0` + `REQ-005` + `ADR-0007` + `MOD-workspace-invite` özetlerini (~1.400 token) enjekte eder. | Geliştirici ajan 50 mesajlık fikir tartışmasını hiç görmez; doğrudan imzalı `CreateInviteTx` kontratını, `AllowedWriteGlobs` sınırını ve kabul kriterlerini alır. |

---

### 1.3 Otomatik Hafıza Bakımı, Eskime ve Sıkıştırma (Decay / Pruning / Compaction)

Proje büyüdükçe hafıza şişmesini (memory bloat) ve çelişen/eskimiş bilgilerin ajanı yanıltmasını önlemek için **Deterministik Yaşam Döngüsü ve Ebbinghaus Sönümlenme Modeli** uygulanır:

#### A. Hafıza Kategorilerine Göre Eskime (Decay) ve TTL Politikası
Her hafıza tipi aynı hızda eskimez. Mevcut [`brain.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go#L510-L527) içindeki `memoryExpiry` mantığı, zaman + **Git Commit Mesafesi (Commit Drift)** ile birleştirilerek genişletilir:

$$S_{\text{retention}}(m) = \text{Importance}(m) \times e^{-\lambda_t \cdot \Delta t_{\text{days}}} \times e^{-\lambda_c \cdot \Delta c_{\text{commits}}} \times (1 + 0.15 \cdot \ln(1 + \text{Confirmations}(m)))$$

| Hafıza Tipi (`entry_type`) | Katman | Zaman Yarı Ömrü ($\lambda_t$) | Git Commit Hassasiyeti ($\lambda_c$) | Otomatik Bakım / Temizleme Davranışı |
|---|---|---|---|---|
| `constraint`, `invariants` | **L0** | $\infty$ (Asla eskimez) | Yok | Yalnızca insan onaylı yeni bir `SpecificationRevision` ile güncellenebilir. |
| `architecture_decision`, `product_decision` | **L2** | $\infty$ (Süresiz) | Düşük (Yalnızca hedef dosyalar silinirse uyarır) | Silinmez; yeni bir ADR geldiğinde `status: superseded` ve `superseded_by: "[[ADR-XXXX]]"` olarak işaretlenir ve aktif L2 indeksinden çıkarılıp L3'e taşınır. |
| `module_contract` (`MOD-*`) | **L2** | Süresiz (Kodla bağlı) | **Çok Yüksek** (`governs_globs` değiştiğinde tetiklenir) | İlgili dosyada commit yapıldığında `IncrementalSync` çalışır; AST imzası değişmişse modül notu otomatik güncellenir. |
| `repository_fact` | **L2** | 7 Gün | **Anlık** (`repository_revision != HEAD` olduğunda) | [`MarkRepositoryFactsStale`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go#L283) ile hedef dosyaya dokunan ilk commit'te `stale` işaretlenir ve yeniden doğrulanır. |
| `risk`, `assumption`, `dependency` | **L2** | 30 Gün | Orta | 30 gün boyunca hiçbir görevde doğrulanmazsa (`confirmation_count == 1`) otomatik `archived` (L3) durumuna düşer. |
| `lesson` (Post-mortem / QA bulgusu) | **L2 $\rightarrow$ L0/L3** | 120 Gün | Düşük | Aynı hata kalıbı $\ge 3$ kez tekrarlanırsa (`confirmation_count >= 3`), `Compactor` bunu L0/L2 kuralına (`constraint`) terfi ettirir; tekil olanlar 120 gün sonra L3'e sıkıştırılır. |

#### B. Üç Aşamalı Sıkıştırma (Compaction) Mekanizması
1. **Anlık Semantik Tekilleştirme (Ingest-Time Deduplication):** Yeni bir hafıza adayı geldiğinde SHA-256 tabanlı `semanticMemoryFingerprint` ([`brain.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go#L529-L550)) ve kosinüs benzerliği ($\text{sim} \ge 0.92$) kontrol edilir. Aynı kavramı anlatan yeni bir kayıt açılmaz; mevcut kaydın `confirmation_count` değeri artırılır ve `evidence` dizisine yeni kanıt eklenir.
2. **Epik Sonu Hafıza Sentezi (Epic Checkpoint Compaction):** Bir Epik altındaki tüm görevler (`TASK-*`) tamamlandığında, görevlere ait geçici handoff notları (`L1`) birleştirilerek tek bir `.multica/memory/05-changelog/EPIC-002-summary.md` özetine (`MemoryCheckpoint`, maks. 400 token) indirgenir; ham görev logları L3 soğuk arşive taşınır.
3. **Supersession Zinciri Budaması (Supersession Pruning):** `ADR-0001` $\rightarrow$ `ADR-0005` $\rightarrow$ `ADR-0009` şeklinde evrilen kararlarda, aktif geri çağırma (retrieval) motoru yalnızca zincirin başındaki `ADR-0009` düğümünü yükler. `ADR-0009` içinde eski kararların neden terk edildiğine dair 2 cümlelik `rationale_summary` tutulur; böylece ajan eski hataları tekrarlamaz ama eski dökümanların token yükünü de taşımaz.

---

## 2. Hafıza Depolama Şeması ve Dizin Anatomisi (Bölüm 1)

### 2.1 `.multica/memory/` Somut Dizin Ağacı

Hafıza sistemi, proje kök dizininde `.multica/` altında **Git tarafından versiyonlanan okunabilir Markdown Vault** ile **`.gitignore` ile hariç tutulan yerel hızlı indeksin** birleşiminden oluşur:

```text
<project-root>/
├── .multica/
│   ├── project.json                        # Taşınabilir proje kimliği ve köken (origin) manifestosu
│   ├── contract.lock.json                  # KAPI/KAYIT kriptografik onay mühürleri (spec_digest, plan_digest)
│   ├── memory/                             # [GIT'E DAHİL] İnsan & Ajan Okunabilir Obsidian/Markdown Vault
│   │   ├── INDEX.md                        # L0 + Proje Haritası (Map of Content - MOC, otomatik üretilir)
│   │   ├── 00-invariants/                  # [L0] Asla budanmayan çekirdek kurallar (Toplam <= 800 token)
│   │   │   ├── INV-001-tech-stack.md       # Teknoloji yığını, çalışma zamanı ve versiyon sınırları
│   │   │   ├── INV-002-coding-rules.md     # Mimari sınırlar (örn: FK yasak, CONCURRENTLY index zorunlu)
│   │   │   └── INV-003-non-goals.md        # Kesinlikle kapsam dışı bırakılan özellikler (Scope Out)
│   │   ├── 01-requirements/                # [L2] Damıtılmış ürün gereksinimleri
│   │   │   ├── REQ-001-workspace-auth.md
│   │   │   └── REQ-002-realtime-sync.md
│   │   ├── 02-decisions/                   # [L2] Mimari ve Ürün Karar Kayıtları (ADR)
│   │   │   ├── ADR-0001-chi-sqlc-backend.md
│   │   │   └── ADR-0002-zustand-query-split.md
│   │   ├── 03-modules/                     # [L2] Derin Modül Sözleşmeleri (Seam, Interface, Globs, AST Refs)
│   │   │   ├── MOD-server-handler.md
│   │   │   ├── MOD-core-state.md
│   │   │   └── MOD-views-projects.md
│   │   ├── 04-glossary/                    # [L0/L2] Ubiquitous Language / Domain Terimler Sözlüğü
│   │   │   └── GLOS-domain-entities.md
│   │   ├── 05-lessons/                     # [L2] QA/Review ve İnsandan Öğrenilen Kalıcı Dersler
│   │   │   └── LES-001-avoid-ssr-vitest-node.md
│   │   └── 06-archive/                     # [L3] Kapanan Epik Özetleri & Superseded Kararlar (Cold Storage)
│   │       ├── epics/
│   │       │   └── EPIC-001-foundation-checkpoint.md
│   │       └── superseded/
│   │           └── ADR-0000-legacy-rest-client.md
│   └── index/                              # [.gitignore'DA] Yerel Türetilmiş Hızlı Arama & Grafik İndeksi
│       ├── memory.sqlite                   # FTS5 (BM25) + sqlite-vec (Embeddings) + Graph Edges + AST Symbols
│       └── ast-cache.json                  # Dosya hash -> Tree-sitter sembol özetleri önbelleği
```

### 2.2 Markdown Dosyaları Frontmatter Metadata ve Bağlantı Standardı

Her hafıza notu **deterministik YAML frontmatter** + **Obsidian `[[WikiLink]]` ilişkileri** + **atomik Markdown gövdesi** standardına uyar. Bu sayede hem bir insan Obsidian/VS Code ile grafiği gezebilir hem de Multica Go/Node ayrıştırıcısı (`VaultParser`) dosyayı sıfır LLM maliyetiyle okuyabilir.

#### Örnek: `.multica/memory/02-decisions/ADR-0002-zustand-query-split.md`
```markdown
---
id: "ADR-0002"
canonical_key: "arch.state.zustand_tanstack_split"
title: "Durum Yönetimi Ayrımı: TanStack Query vs Zustand"
type: "architecture_decision"        # constraint | requirement | architecture_decision | module_contract | glossary | lesson
tier: "L2"                           # L0 (Pinned) | L1 (Working) | L2 (Semantic/Graph) | L3 (Archive)
status: "current"                    # current | superseded | conflicted | stale | archived
authority: "user_decision"           # user_decision (60) | authoritative_spec (50) | deterministic_observation (40) | agent_inference (10)
confidence: 1.0
importance: 0.95
brain_revision: 14
repo_revision: "a8f9d12c4e"
observed_at: "2026-11-03T21:00:00Z"
expires_at: null
token_count: 185
multica_digest: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
tags:
  - "state-management"
  - "frontend"
  - "zustand"
  - "tanstack-query"
governs_globs:
  - "packages/core/**"
  - "packages/views/**"
  - "apps/web/**"
  - "apps/desktop/**"
code_refs:
  - "packages/core/stores/workspace-store.ts#useWorkspaceStore"
  - "packages/core/api/queries.ts"
relations:
  implements:
    - "[[REQ-002-realtime-sync]]"
  constrained_by:
    - "[[INV-001-tech-stack]]"
  governs_modules:
    - "[[MOD-core-state]]"
    - "[[MOD-views-projects]]"
  supersedes: []
  superseded_by: null
---

## Karar (Decision)
API ve sunucu durumu (server state) yalnızca **TanStack Query** tarafından yönetilir. **Zustand** yalnızca istemci durumu (filtreler, taslaklar, modal açık/kapalı durumu, sekme düzeni) için kullanılır.

## Kesin Sınırlar (Invariants)
- `packages/views/` altında Zustand store tanımlamak **yasaktır**; paylaşılan tüm store'lar [[MOD-core-state]] (`packages/core/`) içinde yaşar.
- WebSocket olayları Zustand içine sunucu verisi yazamaz; yalnızca TanStack Query önbelleğini `invalidateQueries` veya `setQueryData` ile günceller.
- Doğrudan `api.*` çağrısı yalnızca auth ve workspace store'larında yapılabilir.

## Etki Alanı (Blast Radius)
Bu karardaki bir değişiklik [[MOD-core-state]] ve [[MOD-views-projects]] modüllerini doğrudan etkiler.
```

### 2.3 Bilgi Grafiği Kenar (Edge) Tipleri Standardı
`VaultMemoryStore`, hem YAML `relations` alanındaki hem de metin içindeki `[[HEDEF-ID|Etiket]]` bağlantılarını ayrıştırarak yönlü bir bilgi grafiği (Directed Knowledge Graph) oluşturur:
- `implements`: `ADR-*` veya `MOD-*` $\rightarrow$ `REQ-*` (Hangi gereksinimi karşılıyor?)
- `constrained_by`: Herhangi bir düğüm $\rightarrow$ `INV-*` (Hangi değişmez kurala tabi?)
- `governs_modules` / `governs_globs`: `ADR-*` $\rightarrow$ `MOD-*` veya dosya glob deseni.
- `depends_on`: `MOD-A` $\rightarrow$ `MOD-B` (Modüller arası çağrı veya paket bağımlılığı: örn. `views -> core + ui`).
- `supersedes` / `superseded_by`: Karar evrimi zinciri.

---

## 3. Token Optimizasyon ve Geri Çağırma Motoru (Retrieval & Compactor Engine) (Bölüm 2)

### 3.1 Katmanlı Token Bütçesi (L0 – L3) ve Sert Sınırlar

Brute-force context stuffing (tüm dosyaları ve geçmişi modele yığma) görev başına **35.000 – 120.000 token** harcarken, Multica'nın **Katmanlı JIT Hafıza Motoru** bir görev çağrısını **maksimum ~2.800 – 3.500 token** hafıza bütçesiyle sınırlar (**%90+ token tasarrufu**):

| Katman | İçerik Tanımı | Yükleme Stratejisi | Token Bütçesi (Sert Sınır) | Budama / Kırpma (Clipping) Politikası |
|---|---|---|---|---|
| **L0: Core Invariants** | `00-invariants/INV-*.md` + Proje Amacı (`Goal`) + `NonGoals` + `ForbiddenDeps` + Ajanın `AllowedWriteGlobs` yetkisi | **Her görevde zorunlu (Pinned Header).** Modelin sistem mesajının en başına sabitlenir; prompt caching (varsa) veya yerel önbellekten sıfır gecikmeyle okunur. | **600 – 900 Token** | **Fail-Closed (Asla kırpılamaz).** Sığmazsa `ErrAuthoritativeContextTruncated` fırlatılır, görev başlatılmaz. |
| **L1: Working Context** | Aktif görev (`NodeSpec`), kabul kriterleri (`AcceptanceCriteria`), doğrudan bağlı olduğu `RequirementIDs` (`REQ-*`), hedef dosyaların AST sembol imzaları ve önceki düğümün `durableHandoffEnvelope` özeti | **Deterministik Görev Bağlantısı (Direct DAG Bind).** Yalnızca aktif düğümün DAG komşuları yüklenir. | **800 – 1.200 Token** | Görev açıklaması ve kabul kriterleri kırpılmaz; öncül handoff çıktıları yalnızca `Decisions` ve `ChangedFiles` alanlarına indirgenir. |
| **L2: Episodic & Semantic Vault** | İlgili `ADR-*`, `MOD-*`, `GLOS-*` ve `LES-*` (Lessons) notları | **JIT Hibrit Geri Çağırma (BM25 + Vector + 1-Hop Graph).** Yalnızca skor eşik değerini ($\tau \ge 0.45$) geçen en alakalı 5–8 atomik not çekilir. | **800 – 1.100 Token** | Düğümler bileşik alaka skoruna ($S_{\text{final}}$) göre sıralanır; bütçe dolduğunda düşük skorlu notların yalnızca başlığı ve `canonical_key` referansı (`[[ADR-0005]]`) bırakılır. |
| **L3: Cold Archive** | Kapanan epiklerin ham geçmişi, eski konuşmalar, `superseded` kararlar, ham test çıktıları | **Varsayılan olarak 0 Token (Asla otomatik yüklenmez).** Yalnızca `EPIC-*-checkpoint.md` özetleri veya ajan açıkça `memory_read_archive(id)` aracını çağırırsa okunur. | **0 – 300 Token** (Yalnızca Epik özeti gerekirse) | Ham loglar bağlama hiç girmez. |

### 3.2 Just-in-Time (JIT) Hibrit Geri Çağırma Algoritması ve Akışı

Bir ajan bir göreve (`issue` / `plan_node`) başladığında [`CompileWorkflowContext`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/context_compiler.go#L131) içindeki `HybridGraphRetriever` şu 6 adımı çalıştırır:

```mermaid
sequenceDiagram
    autonumber
    participant Orch as WorkflowOrchestrator
    participant Comp as ContextCompiler (JIT Engine)
    participant Vault as .multica/memory/ + SQLite/PG Index
    participant AST as AST Symbol Graph
    participant Agent as Target LLM Agent (Claude/GPT/Gemini/Local)

    Orch->>Comp: CompileWorkflowContext(issue, node, roleFamily)
    Comp->>Vault: 1. Yükle: L0 Invariants (INV-*) + Spec Goal/NonGoals (Pinned)
    Comp->>Vault: 2. Yükle: L1 Node AcceptanceCriteria + Linked REQ-* + Predecessor Handoff
    Comp->>AST: 3. Hedef dosya/glob'lar için AST Sembol & Modül Eşleşmesi (MOD-*)
    AST-->>Comp: Eşleşen MOD-* düğümleri ve fonksiyon imzaları
    Comp->>Vault: 4. Hibrit Arama: BM25(Query) + Cosine(QueryVec) -> RRF Top-15
    Comp->>Vault: 5. 1-Hop Graph Expansion: Tohumların [[wikilink]] komşularını (ADR-*, LES-*) çek
    Vault-->>Comp: Aday L2 Düğümleri (Authority, Importance, Recency, TokenCount)
    Comp->>Comp: 6. Submodular Knapsack Bütçeleme (Max 2800-3500 Token) + Digest Mühürleme
    Comp-->>Agent: Deterministik Markdown/XML Context Paketi Enjeksiyonu
```

#### Matematiksel Sıralama ve Seçim Formülü (Composite Retrieval Score):
Her aday L2 hafıza düğümü $m$ için birleşik skor şu formülle hesaplanır:

$$S_{\text{final}}(m, q, r) = \underbrace{\left( \frac{w_{\text{fts}}}{60 + \text{rank}_{\text{fts}}(m, q)} + \frac{w_{\text{vec}}}{60 + \text{rank}_{\text{vec}}(m, q)} \right)}_{\text{RRF Hibrit Skor}} + \underbrace{\beta_{\text{graph}} \cdot \mathbb{I}_{\text{1-hop}}(m)}_{\text{Grafik/AST Bonusu}} + \underbrace{\gamma_{\text{role}}(m, r)}_{\text{Rol Ailesi Bonusu}} + \underbrace{\alpha_{\text{auth}}(m) \cdot S_{\text{retention}}(m)}_{\text{Otorite & Tazelik}}$$

- **$\mathbb{I}_{\text{1-hop}}(m)$:** Düğüm, görevin hedeflediği dosyayı yöneten bir `MOD-*` notuna veya `REQ-*` notuna doğrudan `[[wikilink]]` ile bağlıysa $+0.35$ kesinlik bonusu alır.
- **$\gamma_{\text{role}}(m, r)$:** Mevcut [`brain.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go#L350-L356) içindeki rol ağırlıklandırması korunur (örn: `backend` ajanına `architecture_decision`, `repository_fact`, `constraint` için $+0.8$; `qa` ajanına `requirement`, `risk`, `lesson` için $+0.8$).
- **$\alpha_{\text{auth}}(m)$:** `user_decision` ($60$) ve `authoritative_spec` ($50$) otoritesine sahip notlar, `agent_inference` ($10$) notlarına göre her zaman önceliklidir.
- **Açgözlü Sırt Çantası Seçimi (Greedy Token Knapsack):** Adaylar $S_{\text{final}} / \sqrt{\text{token\_count}(m)}$ yoğunluğuna göre sıralanarak L2 bütçesi (örn. $1.000$ token) dolana kadar seçilir.

---

## 4. Değişiklik Senkronizasyon ve Olay Dinleyici Mimarisi (Event-Driven Memory Updates) (Bölüm 3)

Hafızanın koddan ve görevlerden kopmaması için **4 aşamalı olay güdümlü boru hattı (`Watcher -> Extractor -> Summarizer -> Graph Updater`)** çalışır:

```mermaid
flowchart LR
    subgraph Triggers["Olay Kaynakları (Triggers)"]
        T1["Git Commit / MergeQueue"]
        T2["IDE Dosya Kaydı (fsnotify)"]
        T3["Multica Task Handoff / QA Verdict"]
        T4["HITL Onay Kapıları (Gate 1-4)"]
    end

    subgraph Watcher["1. Watcher & Debouncer"]
        W["Diff & Event Classifier<br/>(Echo Suppression + SHA-256 Check)"]
    end

    subgraph Extractor["2. Deterministic & AST Extractor"]
        E1["Tree-sitter AST Diff<br/>(Değişen fonksiyon/struct/import)"]
        E2["Frontmatter & [[WikiLink]] Parser"]
        E3["Handoff JSON Extractor"]
    end

    subgraph Summarizer["3. Delta Summarizer & Distiller"]
        S1["Sıfır-LLM Deterministik Güncelleme<br/>(Durum, Dosya Hash, AST İmzası)"]
        S2["Asenkron BrainRuntimeExecutor<br/>(Yalnızca Mimari/Ders Çıkarımı Gerekirse)"]
    end

    subgraph Updater["4. Graph Updater & Blast Radius"]
        U1["Vault Markdown Yazıcı (.multica/memory/)"]
        U2["SQLite / PG Brain İndeksleyici"]
        U3["BlastRadiusEngine -> ImpactProposal"]
    end

    Triggers --> W --> Extractor --> Summarizer --> Updater
```

### 4.1 Adım Adım Senkronizasyon Döngüsü

1. **Watcher (Olay Yakalama ve Yankı Engelleme):**
   - **Git / Merge Olayı:** `MergeQueueWorker` bir görevi `develop` dalına merge ettiğinde veya geliştirici yerel ortamda `git commit` attığında değişen dosyalar (`git diff --name-status HEAD~1..HEAD`) yakalanır.
   - **Dosya Sistemi (`fsnotify`):** Kullanıcının `.multica/memory/` veya `docs/` altında yaptığı manuel düzenlemeler $300\text{ms}$ debounce ile yakalanır. `multica_digest` kontrolüyle Multica'nın kendi yazdığı dosyalar için sonsuz döngü (echo loop) engellenir.
   - **Task / Handoff Olayı:** Ajan `implementationHandoffOutput` veya `reviewVerdictOutput` teslim ettiğinde [`PersistSynchronousBrainDecisions`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go#L597) aynı DB transaction'ı içinde tetiklenir.

2. **Extractor (Sıfır-LLM AST ve Yapısal Çıkarım):**
   - Değişen kaynak kod dosyaları **Tree-sitter** ile ayrıştırılarak dışa açık (exported) fonksiyon, sınıf, arayüz (interface/struct) ve paket `import` değişimleri çıkarılır.
   - Eğer yalnızca fonksiyon gövdesi (internal implementation) değişmiş ve dış arayüz (seam/interface) aynı kalmışsa **LLM çağrılmaz**; yalnızca ilgili `MOD-*.md` dosyasının `repo_revision` alanı güncellenir.
   - Eğer bir modülün dış arayüzü (public signature) veya paket bağımlılıkları değişmişse `InterfaceDriftEvent` üretilir.

3. **Summarizer (Seçici Damıtma):**
   - **Senkron (0 ms LLM gecikmesi):** Görev tamamlandığında ajanın handoff çıktısındaki yapılandırılmış `decisions` ve `architecture_choices` alanları doğrudan `.multica/memory/02-decisions/` altına aday ADR notu olarak yazılır.
   - **Asenkron (`BrainRuntimeExecutor`):** Karmaşık hata çözümleri, QA ret bulguları (`changes_requested`) ve yeni keşfedilen riskler arka planda [`enqueueBrainLearning`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/workflowruntime/brain_learning.go#L28) kuyruğuna atılır; en fazla 12 atomik hafıza adayına dönüştürülür.

4. **Graph Updater & Blast Radius (Grafik Güncelleme ve Etki Alanı Hesabı):**
   - `VaultMemoryStore`, güncellenen Markdown notlarını diske yazar, `INDEX.md` (Map of Content) dosyasını yeniler ve yerel `memory.sqlite` ile PostgreSQL `autonomous_project_brain_entry` tablolarını günceller.
   - **Etki Alanı (Blast Radius) Hesabı:** Bir `MOD-A` modülü veya `ADR-X` kararı değiştiğinde, `BlastRadiusEngine` bilgi grafiği üzerinde ters yönde (`<-depends_on`, `<-governs_modules`, `<-implements`) BFS (Breadth-First Search) çalıştırır:
     - **1. Derece Etki (Direct Impact):** Değişen modülü doğrudan çağıran modüller ve bu modüle bağlı aktif/bekleyen görevler (`autonomous_project_plan_node`).
     - **2. Derece Etki (Transitive Impact):** Etkilenen modüllerin üst epikleri ve entegrasyon/QA test düğümleri.
     - Hesaplanan etki alanı [`autonomous_project_brain_impact_proposal`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/impact.go#L148) tablosuna yazılır ve etkilenen görevlerin ajanlarına bir sonraki çalışmada **`[BLAST RADIUS WARNING]`** uyarısı olarak L1 katmanında enjekte edilir.

---

## 5. Çelişki ve Halüsinasyon Kontrol Mekanizması (Consistency Guardrail) (Bölüm 4)

Hafızadaki mevcut kararlarla çelişen kod üretimini veya yetkisiz mimari sapmaları engellemek için **Hem Yazma Anında (Memory Ingest) Hem de Kod Teslim Anında (Pre-Handoff) Çift Yönlü Denetim Motoru** çalışır:

### 5.1 Hafızaya Yazma Anında Çelişki Tespiti (Memory Governance & Authority Matrix)
Mevcut [`RetainMemoryGoverned`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go#L701) mekanizması Vault grafiğiyle birleştirilerek şu 4 katı kuralı uygular:

| Yeni Bilginin Otoritesi | Mevcut Hafızanın Otoritesi | Karşılaştırma Sonucu | Sistemin Otomatik Aksiyonu |
|---|---|---|---|
| `agent_inference` ($10$) | `user_decision` ($60$) veya `authoritative_spec` ($50$) | **Alt Otorite İhlali** | Ajanın çıkardığı karar reddedilir (`governance_state = 'rejected_by_authority'`); L0/L2 hafızası **asla** ezilmez. |
| `agent_inference` ($10$) | `agent_inference` ($10$) (Farklı içerik, aynı `canonical_key` veya zıt semantik) | **Yatay Ajan Çelişkisi** | Her iki kayıt `conflict_group_id` altında bağlanır, `governance_state = 'conflicted'` yapılır ve `BrainImpactMajor` (`replan_required` / insan eskalasyonu) tetiklenir. |
| `user_decision` ($60$) | `user_decision` ($60$) veya daha düşük | **Yetkili Karar Evrimi** | Eski kayıt otomatik olarak `status = 'superseded'`, `superseded_by = newID` yapılır; Vault içindeki eski ADR dosyası `06-archive/superseded/` altına taşınır ve yeni ADR aktif olur. |
| `deterministic_observation` ($40$) (Kod/AST gerçeği) | `architecture_decision` ($50$) | **Kod – Mimari Uyumsuzluğu (Drift)** | Kodun mevcut durumu mimari kararla çelişiyorsa hafıza ezilmez; görev üzerinde `ArchitecturalDriftFinding` açılarak geliştirici ajandan kodu ADR'ye uygun hale getirmesi istenir. |

### 5.2 Kod Teslim Anında Deterministik + Semantik Guardrail (`ConsistencyGuardrailEngine`)
Bir ajan kod yazıp handoff (`implementationHandoffOutput`) sunduğunda, görev `qa_verification_running` aşamasına geçmeden önce **3 aşamalı denetim** çalışır:

1. **Aşama 1: Deterministik Kural ve Sınır Denetleyicisi (`DeterministicContractLinter` - 0 Token):**
   - **Dosya Sınırı (`AllowedWriteGlobs`):** `git diff --name-only` çıktısı, görevin bağlı olduğu `MOD-*` ve ajan rolünün `AllowedWriteGlobs` listesiyle karşılaştırılır. Ayrıca hiçbir geliştirici ajan `.multica/memory/00-invariants/**` veya `.multica/contract.lock.json` dosyalarını değiştiremez.
   - **Yasaklı Paket ve Desen Denetimi (`ForbiddenDeps & AST Rules`):** `INV-*` ve `ADR-*` frontmatter'larında tanımlı `forbidden_imports` (örn. `packages/views` içinde `next/*` veya `react-router-dom` import edilmesi; migration dosyasında `REFERENCES` / `FOREIGN KEY` kullanılması) regex ve AST sorgularıyla taranır. İhlal varsa anında reddedilir.
2. **Aşama 2: Sembol ve Arayüz Sözleşmesi Denetimi (`SeamSignatureVerifier` - 0 Token):**
   - Eğer görev bir modülün içini (`implementation`) değiştirmek üzere atanmışsa ve `ADR` değişikliğini içermiyorsa, `MOD-*.md` içinde kayıtlı `public_seam` fonksiyon imzalarının bozulup bozulmadığı Tree-sitter ile kontrol edilir.
3. **Aşama 3: Çapraz Model Semantik Çelişki Denetimi (`GoalDriftAuditor`):**
   - Deterministik kontrolleri geçen diff özeti ve ajanın beyan ettiği `decisions` listesi, L0 Invariants + aktif L2 ADR'ler ile birlikte [`GoalDriftAuditor`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/workflowruntime/goal_drift_auditor.go) tarafından denetlenir.
   - Eğer üretilen çözüm mevcut bir `ADR-*` veya `INV-*` ile çelişiyorsa, hangi hafıza düğümüyle (`[[ADR-XXXX]]`) hangi satırda çeliştiği raporlanarak görev `in_progress` durumuna geri döndürülür.

---

## 6. Teknoloji Yığını ve Kütüphane Önerileri (LLM-Agnostic & Lightweight) (Bölüm 5)

Multica'nın hem **kendi kendine barındırılan (Self-Hosted / Server)** hem de **yerel CLI / Daemon (`multica daemon`)** mimarisine tam uyum sağlayan, hiçbir model sağlayıcısına (OpenAI/Anthropic) göbekten bağımlı olmayan teknoloji yığını:

| Katman | Yerel / Daemon / CLI Ortamı (Zero-Dependency) | Sunucu / Cluster Ortamı (Multica Go Backend) | Seçim Gerekçesi (Trade-off & Leverage) |
|---|---|---|---|
| **Birincil Doğruluk Kaynağı (Source of Truth)** | `.multica/memory/**/*.md` (Git-backed Markdown + YAML Frontmatter) | `.multica/memory/**/*.md` $\leftrightarrow$ PostgreSQL `autonomous_project_brain_entry` | İnsan ve ajan tarafından doğrudan okunabilir, `git diff`/`git blame` ile izlenebilir, başka bir ortama taşındığında (`multica project export/import`) sıfır veri kaybıyla çalışır. |
| **Vektör & Tam Metin (Hybrid Search) Veritabanı** | **SQLite (`modernc.org/sqlite` veya `mattn/go-sqlite3`) + `FTS5` (BM25) + `sqlite-vec`** (Tek dosya: `.multica/index/memory.sqlite`) | **PostgreSQL + `tsvector` (GIN) + `pgvector` (HNSW)** (Halihazırda [`brain.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/brain.go) içinde kurulu) | Hem sunucuda hem yerelde SQL tabanlı RRF (BM25 + Cosine) sorgusu aynı mantıkla çalışır; harici ağır servis (Milvus, Elasticsearch, Qdrant) kurulumu gerektirmez. |
| **Modelden Bağımsız Embedding Motoru (`MemoryEmbedder` Seam)** | **1. Yerel Varsayılan:** `ONNX Runtime` / `FastEmbed` (`BAAI/bge-small-en-v1.5` veya çok dilli `intfloat/multilingual-e5-small`, 384/768 dim, CPU'da <15ms)<br>**2. Fallback:** Salt BM25 + Graph Traversal (Embedding kapalıyken bile %100 çalışır) | [`projectorchestration/embedding.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/embedding.go) içindeki `MemoryEmbedder` arayüzü arkasına:<br>- `LocalONNXEmbedder` (Varsayılan, ücretsiz, offline)<br>- `OllamaEmbedder` (`nomic-embed-text`)<br>- `OpenAIEmbedder` (Opsiyonel) | Embedding üretimi bir **Adapter** olarak [`MemoryEmbedder`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/embedding.go#L25-L27) seam'i arkasına gizlenir. Metadata'da `embedding_model` ve `embedding_dim` tutularak model değiştiğinde yalnızca `.multica/index/` yeniden oluşturulur. |
| **Markdown & WikiLink Ayrıştırıcı (Parser)** | **Go:** `yuin/goldmark` + `goldmark-meta` + özel `WikiLinkExtender` (`[[ID\|Label]]` AST düğümü)<br>**TS/UI:** `remark` + `remark-frontmatter` + `remark-wiki-link` | Aynı `projectbundle/vault_parser.go` paketi | Regex ile kırılgan metin bölmek yerine Markdown AST üzerinden başlık bazlı (section-level) Contextual Chunking ve kesin `[[wikilink]]` grafiği çıkarımı sağlar. |
| **Kod AST & Sembol Analizi** | **Tree-sitter** (`smacker/go-tree-sitter` veya `web-tree-sitter` Go/TS/Python/Rust gramerleri) | Daemon üzerinde çalışıp sembol grafiğini (`ast-cache.json`) üretir | LSP (Language Server) ayağa kaldırma maliyetine girmeden milisaniyeler içinde değişen fonksiyon imzalarını, import'ları ve sembol referanslarını çıkarır. |
| **Token Sayacı & Bütçeleyici** | `pkoukk/tiktoken-go` (`o200k_base` / `cl100k_base` yaklaşık tahminleyici) + UTF-8 Rune Fallback ([`EstimateContextTokens`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/context.go#L49)) | `projectorchestration/context.go` | Ağ çağrısı yapmadan deterministik token bütçelemesi sağlar. |

---

## 7. Aşama Aşama Uygulama Yol Haritası (Implementation Roadmap) (Bölüm 6)

Geliştirme süreci, mevcut Multica kod tabanını kırmadan artımlı olarak değer üreten **4 Faz (MVM'den Tam Otonom Etki Analizine)** halinde planlanmıştır:

### Faz 1: Minimum Viable Memory (MVM) — Markdown Vault Şeması & L0/L1 Deterministik Enjeksiyon
- **Hedef:** `.multica/memory/` dizin yapısının oluşturulması, mevcut DB kararlarının Markdown Vault olarak dışa/içe aktarılması ve L0/L1 katmanlarının her ajana deterministik enjeksiyonu.
- **Teslimatlar:**
  1. `server/internal/projectbundle/vault.go`: `.multica/memory/` dizin ağacını (`00-invariants/` .. `06-archive/`), YAML frontmatter şemasını ve `INDEX.md` dosyasını okuyan/yazan `VaultMemoryStore` modülü.
  2. `server/internal/projectorchestration/distiller.go`: Onaylanan `ProjectSpecification` (`GATE-1`) ve `Plan` (`GATE-3`) verilerinden otomatik olarak `INV-*.md`, `REQ-*.md` ve `ADR-*.md` notlarını üreten boru hattı.
  3. [`context_compiler.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/context_compiler.go) güncellemesi: `L0` (Invariants) bloğunun `PinnedInvariantHeader` olarak ayrılması ve `ErrAuthoritativeContextTruncated` fail-closed korumasının Vault notlarıyla bağlanması.
- **Kabul Kriteri (Gate):** Bir proje onaylandığında `.multica/memory/` altında geçerli frontmatter ve `multica_digest` içeren Markdown dosyaları oluşmalı; `git status` temiz ve deterministik olmalı.

### Faz 2: Hibrit Bilgi Grafiği (WikiLinks + BM25 + Yerel Vektör) ve JIT L2 Retriever
- **Hedef:** `[[wikilink]]` grafik motorunun, yerel embedding adaptörünün ve 3-yollu RRF geri çağırma motorunun devreye alınması.
- **Teslimatlar:**
  1. Veritabanı migration'ı (`migrations/630..631`): `autonomous_project_brain_edge` tablosu (`from_key`, `to_key`, `relation_type`, `weight`) ve `CONCURRENTLY` indeksleri (FK kullanılmadan uygulama katmanında transaction ile yönetilir).
  2. `server/internal/projectorchestration/embedding_local.go`: [`MemoryEmbedder`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/embedding.go#L25) arayüzünü gerçekleyen sağlayıcıdan bağımsız yerel/OpenAI-uyumlu embedding adaptörü ve `embedding_model` metadata takibi.
  3. `server/internal/projectorchestration/hybrid_retriever.go`: BM25 + Vector + 1-Hop Graph Expansion birleşimini çalıştıran ve görev başına $\le 3.500$ token bütçesini aşmayan `RetrieveJIT` motoru.
- **Kabul Kriteri (Gate):** Salt vektör aramasının kaçırdığı 1-hop bağlı bir `INV-*` veya `ADR-*` kısıtı, `[[wikilink]]` komşuluk yayılımı sayesinde %100 isabetle `ContextPackage` içine dahil edilmeli.

### Faz 3: Olay Güdümlü Senkronizasyon, AST Bağlantısı ve Otomatik Hafıza Bakımı (Compactor)
- **Hedef:** Kod ve görev değişikliklerinde hafızanın kendi kendini güncellemesi, eskimiş bilgilerin budanması ve Epik sonu sıkıştırması.
- **Teslimatlar:**
  1. `server/internal/daemon/memory_watcher.go`: Git commit kancası ve `fsnotify` izleyicisi ile değişen dosyaların AST sembol farklarını çıkarıp `MOD-*.md` notlarını güncelleyen daemon işçisi.
  2. `server/internal/projectorchestration/compactor.go`: Ebbinghaus + Git commit mesafesiyle `stale` / `expired` kayıtları L3 arşivine (`06-archive/`) taşıyan ve kapanan epiklerden `EPIC-*-checkpoint.md` üreten `MemoryLifecycleCompactor`.
- **Kabul Kriteri (Gate):** 50 görevlik bir simülasyonda aktif L2 hafıza boyutu sabit bir asimptotta kalmalı (memory bloat = 0) ve `superseded` hiçbir karar ajan bağlamına sızmamalı.

### Faz 4: Tam Otonom Etki Analizi (Blast Radius) ve Çelişki Guardrail Motoru
- **Hedef:** Değişikliklerin diğer modüllere etkisini önceden hesaplayan `BlastRadiusEngine` ve kod teslimatında çelişkileri yakalayan `ConsistencyGuardrailEngine`.
- **Teslimatlar:**
  1. `server/internal/projectorchestration/blast_radius.go`: AST çağrı grafiği + `[[wikilink]]` komşuluk matrisi üzerinde geçişli etki analizi yapan ve [`AssessMemoryImpact`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/impact.go#L61) fonksiyonunu grafik tabanlı hale getiren motor.
  2. `server/internal/projectorchestration/guardrails.go`: Handoff öncesi `AllowedWriteGlobs`, `ForbiddenDeps`, `SeamSignatureVerifier` ve `GoalDriftAuditor` kontrollerini çalıştıran doğrulayıcı.
  3. **Frontend (`packages/views/projects/`):** Proje arayüzünde etkileşimli **Knowledge Graph & Blast Radius Görüntüleyicisi** (hangi ADR'nin hangi modülü ve görevi etkilediğini gösteren grafik görünümü).
- **Kabul Kriteri (Gate):** Bir modülün dış arayüzü veya onu yöneten ADR değiştiğinde, bağımlı tüm görevler deterministik olarak `affected_node_keys` listesinde işaretlenmeli; L0/ADR kurallarını ihlal eden bir kod handoff'u QA aşamasına geçemeden otomatik reddedilmeli.
