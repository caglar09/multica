# Multica: Uçtan Uca Otonom Proje Yaşam Döngüsü, Dinamik Ekip Yönetimi ve Çift Yönlü Dokümantasyon/Durum Senkronizasyon Sistemi — Mimari ve Uygulama Planı

> **Durum:** Hedef Mimari & Uygulama Planı (KAPI/KAYIT Denetimleri ve ADR-0003 ile Tam Uyumlu)
> **Temel Referanslar:**
> - [`docs/kapi-kayit-analiz-ve-uygulama-plani.md`](file:///Users/caglar/Desktop/Frontend/multica/docs/kapi-kayit-analiz-ve-uygulama-plani.md)
> - [`docs/architecture/ADR-0003-project-intent-approval-ledger.md`](file:///Users/caglar/Desktop/Frontend/multica/docs/architecture/ADR-0003-project-intent-approval-ledger.md)
> - [`docs/reviews/autonomous-project-os-post-implementation-audit.md`](file:///Users/caglar/Desktop/Frontend/multica/docs/reviews/autonomous-project-os-post-implementation-audit.md)
> - [`docs/architecture/Static project import 2 implementation_plan.md`](file:///Users/caglar/Desktop/Frontend/multica/docs/architecture/Static%20project%20import%202%20implementation_plan.md)
> - `Thread: Autonomous Project Approval and Portability Audit` (`ref=thread_1b1c39de-3f96-4305-ace1-b31fae83a7b1` — KAPI/KAYIT kararları ve `migrations/610..619` bulguları)

---

## 0. Yönetici Özeti ve Derin Modül (Deep Module) Tasarım Felsefesi

Mevcut Multica Otonom Proje İşletim Sistemi (`projectorchestration`, `workflowruntime`, `teamprovision`, `projectbundle`), `migrations/610..619` ile **KAPI** (`autonomous_project_specification_approved`, `autonomous_project_plan_executable`) ve **KAYIT** (`autonomous_project_approval_event`) temellerine kavuşmuştur. Ancak ham bir fikirden `"Done"` durumuna kadar **kesintisiz, insan denetimli (HITL) ve dosya sistemiyle çift yönlü senkronize** çalışabilmesi için 6 temel boşluk kapatılmalıdır:

| # | Mevcut Problem | Hedef Derin Modül (Deep Module) | Arayüz (Seam / Interface) | Gizlenen Karmaşıklık (Deep Implementation) |
|---|---|---|---|---|
| **1** | **Yetersiz Ön Projelendirme:** Ham fikirden doğrudan şablona atlanması; interaktif keşif eksikliği. | `ScopingEngine` (`projectorchestration/scoping.go`) | `AdvanceDiscoveryTurn(ctx, sessionID, userReply) -> (ScopingState, *ProjectLeaderSpecificationProposal)` | Çok turlu soru-cevap durum takibi, eksik boyut analizi (Persona, Scope In/Out, MVP, NFR, Kısıtlar), `ProjectSpecification` sentezi ve SHA-256 `spec_digest` üretimi. |
| **2** | **Kör Ekip Ataması:** Kullanıcının ajanları/rolleri ekleyip çıkaramaması, yalnızca runtime seçebilmesi. | `DynamicTeamAssembler` (`teamprovision/assembler.go`) | `ProposeAndMutateDraft(ctx, projectID, mutations) -> (TeamDraft, Digest)` | Spec gereksinimlerinden dinamik rol/yetki matrisi çıkarımı, rol ekleme/çıkarma/yetki sınırlandırma, kanonik `team_selection_digest` ve `RecordApprovalTx` kaydı. |
| **3** | **Görev Kırılımı & Plan Kapısı:** Kullanıcıya DAG üzerinde interaktif düzenleme imkanı sunulmadan planın onaylanması. | `InteractivePlanGate` (`projectorchestration/plan_gate.go`) | `MutateDraftPlanTx(ctx, tx, planID, ops) -> (StoredPlan, PlanDigest)` | Onay öncesi DAG üzerinde node ekleme/silme/sıralama, çift yönlü `ValidateRequirementCoverage` (req $\leftrightarrow$ node), `autonomous_project_plan_digest` kilidi. |
| **4** | **Eksik Doğrulama & Görev HITL Kapısı:** QA geçtikten sonra insan onayı olmadan görevin kapanabilmesi. | `EvidenceReviewGate` (`workflowruntime/evidence_gate.go`) | `SubmitTaskEvidence(ctx, taskID, bundle) -> GateVerdict` & `ApproveTaskDeliverableTx(ctx, tx, nodeID, actor, digest)` | Developer `implementationHandoffOutput` + OCI/Playwright `QualityGateRun` + Git `ChangeSet` SHA'larını tek bir `EvidenceBundle` altında birleştirip `awaiting_human_review` kapısında bekletme. |
| **5** | **Çift Yönlü Senkronizasyon Boşluğu:** DB state ile repo içindeki `docs/PRD.md`, `ARCHITECTURE.md`, `TASKS.md` dosyalarının kopması. | `BidirectionalSyncEngine` (`projectorchestration/docsync.go` + `daemon/docsync_watcher.go`) | `RenderCanonicalDocs(state) -> DocTree` & `ParseAndReconcileDocs(ctx, diff) -> SyncResolution` | Deterministic AST/Frontmatter (`multica_rev`, `multica_digest`) serileştirme, fsnotify/git-hook izleme, 3-way merge ve conflict durumunda `ChangeApprovalRequired` üretimi. |
| **6** | **Context Drift & Kural Aşınması:** Uzun görevlerde ilk sözleşmenin (`NonGoals`, `Constraints`) unutulması/ezilmesi. | `ImmutableGuardrailCompiler` (`projectorchestration/guardrails.go`) | `CompilePinnedContext(ctx, req) -> ContextBundle` & `VerifyDiffInvariants(ctx, diff, spec) -> GuardrailReport` | Asla budanmayan (non-prunable) Pinned Invariant Header, hiyerarşik bellek özeti (`MemoryCheckpoint`), pre-handoff diff linter ve sürekli `GoalDriftAuditor`. |

---

## 1. Sistem Mimarisi ve Durum Makinesi (State Machine)

### 1.1 Proje Yaşam Döngüsü Durum Makinesi (Fikirden Done'a)

Proje, hiçbir adımı atlanamayan 7 ana durum ve **4 Zorunlu İnsan Onay Kapısı (HITL Gate)** üzerinden ilerler. Tüm kapı geçişleri [`autonomous_project_approval_event`](file:///Users/caglar/Desktop/Frontend/multica/server/migrations/611_autonomous_project_approval_event.up.sql) tablosuna `RecordApprovalTx` ile kaydedilir.

```mermaid
stateDiagram-v2
    [*] --> IdeaSubmitted: Ham Fikir Girişi (1 Cümle / Paragraf)

    state "Aşama 1: İnteraktif Keşif & PRD" as S1 {
        IdeaSubmitted --> ScopingDialogue: PM Ajanı Soru-Cevap Döngüsü (Tur 1..N)
        ScopingDialogue --> ScopingDialogue: Eksik Boyut Varsa (Persona / Scope / MVP / Kısıt)
        ScopingDialogue --> SpecAwaitingApproval: PM Spec Taslağını Dondurur (spec_digest)
    }

    SpecAwaitingApproval --> ScopingDialogue: [HITL GATE 1: RED] (Gerekçe ile PM'e İade)
    SpecAwaitingApproval --> SpecApproved: [HITL GATE 1: ONAY] (POST spec/approve + İlk Docs Sync)

    state "Aşama 2: Dinamik Ekip Kurulumu" as S2 {
        SpecApproved --> TeamDraftProposed: Spec'e Uygun Ajan Rolleri & Matris Önerisi
        TeamDraftProposed --> TeamDraftProposed: Kullanıcı Ajan Ekler / Çıkarır / Yetki Düzenler
        TeamDraftProposed --> TeamAwaitingConfirm: Ekip Seçimi Dondurulur (team_selection_digest)
    }

    TeamAwaitingConfirm --> TeamDraftProposed: [HITL GATE 2: REVİZYON]
    TeamAwaitingConfirm --> TeamProvisioned: [HITL GATE 2: ONAY] (POST team/confirm -> Ajanlar Instantiate Edilir)

    state "Aşama 3: Görev Dekompozisyonu & Planlama" as S3 {
        TeamProvisioned --> TaskDecomposing: PM Ajanı Epik & Atomik Görev Ağacını (DAG) Üretir
        TaskDecomposing --> PlanAwaitingApproval: Coverage Validator Geçer + plan_digest Hesaplanır
        PlanAwaitingApproval --> PlanAwaitingApproval: Kullanıcı Görev Ekler / Çıkarır / Sıra Değiştirir (Yeni Digest)
    }

    PlanAwaitingApproval --> TaskDecomposing: [HITL GATE 3: RED] (Yeniden Planlama Talebi)
    PlanAwaitingApproval --> PlanActive: [HITL GATE 3: ONAY] (POST plan/approve + TASKS.md Sync)

    state "Aşama 4 & 5: Yürütme, Kanıt ve Çift Yönlü Sync" as S4 {
        PlanActive --> ExecutingDAG: autonomous_project_plan_executable(plan_id) == TRUE
        ExecutingDAG --> SpecAwaitingApproval: Diskten veya UI'dan Kapsam Değişikliği (ChangeRequest)
        ExecutingDAG --> ProjectPromoted: Tüm Görevler Human-Approved + MergeQueue 'develop' -> 'master'
    }

    ProjectPromoted --> [*]: Proje Tamamlandı (Done)
```

### 1.2 Görev (Task / Plan Node) Seviyesi Durum Makinesi ve Adaptif HITL Kapısı

Geliştirici ajan hiçbir görevi doğrudan `"done"` / `"completed"` yapamaz. Görev; Geliştirici $\rightarrow$ Otomatik Kalite Kapısı (OCI) $\rightarrow$ Bağımsız QA/Test Ajanı $\rightarrow$ Kanıt Paketi aşamalarından geçer. **İnsan Onay Kapısı (HITL Gate 4)** ise görevin büyüklüğüne ve risk sınıfına (`RequiresHumanReview(node, diffStats)`) göre **adaptif** çalışır:
- **Küçük / Kozmetik / Düşük Riskli Görevler (`RiskLow`, örn. "buton rengi değişimi", küçük UI/metin düzeltmeleri):** Bağımsız QA ajanı ve deterministik testler kanıt paketiyle onayladığında (`evidence_digest`), insanı gereksiz test yüküyle yormadan `RecordApprovalTx(actor_type='system', policy_ref='qa_verified_low_risk_auto_merge')` ile doğrudan `merge_queued` aşamasına geçer.
- **Kapsamlı Feature Görevleri, Epik Teslimatları ve Orta/Yüksek Riskli Görevler (`RiskMedium`, `RiskHigh`, `RiskCritical`, `IsEpic`, DB migration, API/Mimari kontrat değişimi veya çoklu dosya/yüksek satır değişimi):** QA kanıt paketi hazırlandıktan sonra zorunlu olarak `awaiting_human_review` durumuna geçer ve kullanıcının onayına sunulur.

```mermaid
stateDiagram-v2
    [*] --> pending: Plan Onaylandı (Node Oluştu)
    pending --> ready: Bağımlı Olduğu Node'lar 'completed' Oldu
    ready --> in_progress: ensureProjectNodeIssue (FOR UPDATE Kilidi + Issue Bind + Dev Ajan Ataması)

    in_progress --> dev_handoff_submitted: Dev Ajan 'implementationHandoffOutput' + Git Commit SHA Teslim Etti
    dev_handoff_submitted --> in_progress: Guardrail / Şema İhlali (Eksik Commit SHA, Non-Goal İhlali)

    dev_handoff_submitted --> deterministic_gates_running: Daemon OCI Runner (Build, Unit Test, Lint)
    deterministic_gates_running --> in_progress: [OTOMATİK RED] Exit Code != 0 (Loglarla Dev Ajana İade)

    deterministic_gates_running --> qa_verification_running: Deterministik Testler Geçti -> Bağımsız QA Ajanı Tetiklendi
    qa_verification_running --> in_progress: [QA RED] 'changes_requested' veya GoalAlignmentScore < 80

    qa_verification_running --> merge_queued: [QA ONAY + KÜÇÜK/DÜŞÜK RİSKLİ TASK] (Otomatik Kanıtlı Geçiş)
    qa_verification_running --> awaiting_human_review: [QA ONAY + KAPSAMLI FEATURE / EPİK / YÜKSEK RİSK] (evidence_digest)
    awaiting_human_review --> in_progress: [HITL GATE 4: İNSAN REDDİ] (Revizyon Notu ile Dev Ajana İade)
    awaiting_human_review --> merge_queued: [HITL GATE 4: İNSAN ONAYI] (POST nodes/{id}/approve-deliverable)

    merge_queued --> completed: MergeQueueWorker 'develop' Dalına Merge Etti + Otomatik TASKS.md [x] Sync
    merge_queued --> in_progress: Merge Çakışması Çözülemedi
    completed --> [*]
```

### 1.3 Onay Kapıları (HITL Gates) Özeti ve Geri Dönüş (Rollback/Revision) Yolları

| Kapı Kodu | Tetiklendiği Aşama | Ledger `subject_type` | Digest Fonksiyonu (PostgreSQL) | Politika ve Geri Dönüş Yolu |
|---|---|---|---|---|
| **GATE-1** | PRD & Proje Sözleşmesi | `specification_revision` | `autonomous_project_specification_digest(rev_id)` | `POST .../specification/reject` zorunlu `rationale` alır; PM oturumuna sistem mesajı düşer, PM yeni revision (`rev+1`) üretir. Onaylandığında **ekstra onay sormadan** otomatik diske (`docs/PRD.md`, `ARCHITECTURE.md`) yazılır. |
| **GATE-2** | Dinamik Ekip Kompozisyonu | `team_draft` | `autonomous_project_team_selection_digest(selections)` | Kullanıcı UI'dan rol ekler/çıkarır veya yetki/runtime değiştirir (`PUT .../team/draft`); onay verilene kadar hiçbir `agent` satırı oluşturulmaz. |
| **GATE-3** | Görev Ağacı (Task DAG) | `plan` | `autonomous_project_plan_digest(plan_id)` | Kullanıcı görev ağacını düzenler (`PATCH .../plan/draft-nodes`) veya görev bazında `human_review_required` bayrağını değiştirebilir. Onaylandığında **ekstra onay sormadan** otomatik `docs/TASKS.md` dosyasına yazılır. |
| **GATE-4** | Adaptif Görev Teslimatı & Kanıt | `task_deliverable` *(Yeni)* | `autonomous_project_node_evidence_digest(node_id)` | **Adaptif:** Küçük/kozmetik (`RiskLow` + dar kapsamlı) görevler bağımsız QA kanıtıyla otomatik merge kuyruğuna girer (`actor_type='system'`). Kapsamlı feature/epik/mimari görevler insan onayına (`awaiting_human_review`) düşer; reddedilirse Geliştirici Ajana (`in_progress`) döner. |
| ** Otomatik Sync** | Çift Yönlü Disk $\leftrightarrow$ Platform Eşitleme | `specification_revision` / `plan` | `autonomous_project_specification_digest` / `plan_digest` | **Sıfır Ek Onay:** Multica'da onaylanan her karar diske anında otomatik yazılır. Proje sahibinin kendi yerel diskinde (IDE'de) kaydettiği `PRD.md`/`TASKS.md` değişiklikleri de doğrudan yetkili kullanıcı iradesi (`origin='local_disk_owner'`) kabul edilerek ikinci bir onay sormadan Multica'ya eşitlenir. |

---

## 2. Ön Projelendirme & PRD Sentez Motoru (Aşama 1)

### 2.1 Derin Modül Tasarımı: `ScopingEngine`
Kullanıcı tek bir cümleyle (örn. *"Bana abonelik takip uygulaması yap"*) geldiğinde sistem doğrudan görev planlamasına **geçemez**. `MikaProjectLeaderExecutor` ([`project_leader_executor.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/workflowruntime/project_leader_executor.go)) üzerinde çalışan **Keşif Protokolü** devreye girer.

### 2.2 Çok Turlu Keşif Diyaloğu ve Boyut Matrisi (Discovery Rubric)
PM Ajanı her turda kullanıcının girdisini 5 zorunlu boyuta göre değerlendirir. Eksik veya belirsiz boyutlar netleşmeden `SpecificationProposal` üretemez; bunun yerine en fazla 4 odaklı soru içeren yapılandırılmış bir keşif yanıtı döner:

1. **Hedef Kitle & Persona (`target_personas`):** Kim kullanacak? (B2C bireysel, B2B ekip, iç araç vb.)
2. **Kesin Sınırlar (`in_scope` / `non_goals`):** Projenin **yapacakları** ve özellikle **yapmayacakları** (Scope Out).
3. **MVP İsterleri vs. Sonraki Fazlar (`mvp_requirements` / `future_backlog`):** İlk sürümde olmazsa olmaz kabul kriterleri.
4. **Teknik Kısıtlar & Platformlar (`constraints` / `target_platforms`):** Web/Mobile/Desktop, dil/framework tercihleri, dış API veya güvenlik kısıtları.
5. **Bitiş Kriterleri (`definition_of_done` & `acceptance_expectations`):** Projenin tamamlandığını hangi somut test/kanıt kanıtlayacak?

### 2.3 PM Keşif Yanıt ve PRD Sentez Veri Modeli (`projectorchestration/change_model.go`)

Mevcut [`ProjectSpecification`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/change_model.go#L53-L62) ve [`ProjectLeaderResponse`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/project_leader.go#L23-L27) şemaları, geriye dönük uyumluluk korunarak aşağıdaki şekilde genişletilir:

```go
// ProjectLeaderDiscoveryPrompt PM ajanının eksik boyutları netleştirmek için
// kullanıcıya yönelttiği yapılandırılmış keşif sorularıdır.
type ProjectLeaderDiscoveryPrompt struct {
	ReadinessScore     int                      `json:"readiness_score"` // 0..100 (<85 ise spec dondurulamaz)
	MissingDimensions  []string                 `json:"missing_dimensions"`
	Questions          []DiscoveryQuestion      `json:"questions"`
	DraftSummarySoFar  string                   `json:"draft_summary_so_far"`
}

type DiscoveryQuestion struct {
	ID          string   `json:"id"`
	Dimension   string   `json:"dimension"` // "persona" | "scope_bounds" | "mvp_features" | "tech_constraints" | "dod"
	Question    string   `json:"question"`
	Suggestions []string `json:"suggestions,omitempty"` // Kullanıcının tek tıkla seçebileceği öneriler
}

// Genişletilmiş ProjectSpecification (Immutable Project Contract)
type ProjectSpecification struct {
	Goal                      string                     `json:"goal"`
	Summary                   string                     `json:"summary"`
	Personas                  []SpecificationPersona     `json:"personas,omitempty"`
	ScopeIn                   []string                   `json:"scope_in,omitempty"`
	NonGoals                  []string                   `json:"non_goals"` // Scope Out (Değişmez Sınırlar)
	Requirements              []SpecificationRequirement `json:"requirements"` // MVP + Priority etiketli
	DeferredFeatures          []string                   `json:"deferred_features,omitempty"` // Faz-2 / Opsiyonel
	ArchitectureContract      *ArchitectureContract      `json:"architecture_contract,omitempty"`
	NonFunctionalRequirements []string                   `json:"non_functional_requirements"`
	Constraints               []string                   `json:"constraints"` // Immutable Invariants
	DefinitionOfDone          []string                   `json:"definition_of_done"`
	AcceptanceExpectations    []string                   `json:"acceptance_expectations"`
}

type SpecificationPersona struct {
	Role        string   `json:"role"`
	Description string   `json:"description"`
	Goals       []string `json:"goals"`
}

type ArchitectureContract struct {
	TargetPlatforms []string `json:"target_platforms"` // ["web", "mobile", "backend", "cli"]
	TechStack       []string `json:"tech_stack"`
	DirectoryLayout []string `json:"directory_layout"`
	ForbiddenDeps   []string `json:"forbidden_deps,omitempty"`
}
```

### 2.4 Sentez ve Onay Akışı
1. Kullanıcı soruları yanıtladığında (veya *"Önerilen varsayılanlarla devam et"* dediğinde), PM ajanı `ReadinessScore >= 85` ile `ProjectLeaderSpecificationProposal` döner.
2. `RecordProjectLeaderSpecificationProposal` bunu `autonomous_project_specification_revision` tablosuna `activate=false` olarak yazar ve `ChangeApprovalRequired` durumunda bir sözleşme kartı açar.
3. Kullanıcı [`AutonomousSpecificationApprovalCard`](file:///Users/caglar/Desktop/Frontend/multica/packages/views/projects/components/autonomous-specification-approval-card.tsx) üzerinden sözleşmeyi onayladığında:
   - `POST /api/projects/{id}/autonomous/specification/approve` çağrılır.
   - `autonomous_project_specification_head` güncellenir ve `autonomous_project_approval_event` tablosuna `actor_type='human'` kaydı düşülür.
   - **Aşama 5 tetiklenir:** Projenin bağlı `local_directory` / repo dizinine `docs/PRD.md` ve `docs/ARCHITECTURE.md` dosyaları deterministik olarak yazılır.

---

## 3. Dinamik Ekip Yönetim Modeli (Aşama 2)

### 3.1 Mevcut Durum ve Kapatılan Boşluk
Mevcut [`teamprovision/draft.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/teamprovision/draft.go) yalnızca sabit bir `plan` JSONB üretmekte ve kullanıcının mevcut rollere `runtime_id` / `skill_ids` atamasına izin vermektedir; kullanıcı ekibe yeni bir rol ekleyememekte, gereksiz bir rolü çıkaramamakta veya rolün yetki sınırlarını (`capabilities`, `responsibilities`, `allowed_paths`) düzenleyememektedir.

### 3.2 Ajan Rol Şablonları ve Yetki Sınırları (Permission & Tool Matrix)

Her ajan rolü, çalışma zamanında (`daemon` ve `workflowruntime`) zorlanan katı bir **Yetki Zarflaması (Capability Envelope)** ile çalışır:

| Rol (`role`) | Aile (`family`) | Dosya Yazma Yetkisi (`WriteGlobs`) | Komut / Araç Yetkisi | Görev Kapatma / Onay Yetkisi |
|---|---|---|---|---|
| `product_manager` | `product` | Yalnızca `docs/PRD.md`, `docs/ROADMAP.md` (Onaylı Proposal ile) | Salt-okunur analiz, `SpecificationProposal` ve `ProjectChangeProposal` üretimi | Görev kapatamaz; yalnızca plan/spec önerir. |
| `solution_architect` | `architecture` | `docs/ARCHITECTURE.md`, `docs/architecture/**`, şema/kontrat dosyaları | Mimari doğrulama, bağımlılık analizi, ADR yazımı | Kodu doğrudan merge edemez; mimari inceleme (`reviewVerdictOutput`) verir. |
| `frontend_engineer` | `engineering` | `apps/web/**`, `apps/desktop/**`, `packages/ui/**`, `packages/views/**`, `packages/core/**` | İzole git worktree'de kodlama, birim test çalıştırma | Görevi `"completed"` yapamaz; yalnızca `implementationHandoffOutput` teslim eder. |
| `backend_engineer` | `engineering` | `server/**`, `packages/core/**` | İzole git worktree'de Go/SQL kodlama, test çalıştırma | Görevi `"completed"` yapamaz; yalnızca `implementationHandoffOutput` teslim eder. |
| `mobile_engineer` | `engineering` | `apps/mobile/**`, `packages/core/**` | Mobil bileşen ve test geliştirme | Görevi `"completed"` yapamaz; yalnızca `implementationHandoffOutput` teslim eder. |
| `qa_engineer` | `qa` | Yalnızca `e2e/**`, `**/*.test.*`, `*_test.go` (Uygulama kodunu değiştiremez!) | OCI Quality Runner, Playwright E2E, `reviewVerdictOutput` ve `EvidenceBundle` üretimi | Kodu değiştiremez; yalnızca kanıt paketiyle QA onayı veya `changes_requested` verir. |
| `code_reviewer` | `review` | **Hiçbir dosyaya yazamaz (Read-Only)** | Git diff inceleme, `GoalDriftAuditor` ve `RequirementAttestations` kontrolü | Yalnızca `approved` veya `changes_requested` kararı üretir. |
| `documentation_agent` *(Yeni)* | `documentation` | `docs/**`, `README.md`, `CHANGELOG.md` | Kod ve mimari kararları dokümantasyonla eşitleme | Yalnızca doküman handoff'u üretir. |

> [!IMPORTANT]
> **Ayrık Görev İlkesi (Separation of Duties Invariant):** Bir planda en az 1 uygulama (`engineering`) rolü ve en az 1 bağımsız doğrulama (`qa_engineer` veya `code_reviewer`) rolü bulunması **zorunludur**. Kullanıcı UI'da tüm doğrulama ajanlarını silmeye çalışırsa `ErrVerificationRoleRequired` hatası döner.

### 3.3 Veri Şeması ve Kullanıcı Düzenleme Akışı (UX & API)

`teamprovision.RoleSpec` yapısı yetki sınırlarını içerecek şekilde genişletilir:

```go
type RoleAuthorityBoundary struct {
	AllowedWriteGlobs []string `json:"allowed_write_globs"`
	ForbiddenGlobs    []string `json:"forbidden_globs,omitempty"`
	CanExecuteShell   bool     `json:"can_execute_shell"`
	CanMutateRepo     bool     `json:"can_mutate_repo"`
	CanApproveQA      bool     `json:"can_approve_qa"`
}

type RoleSpec struct {
	Role             string                `json:"role"`
	Family           string                `json:"family"`
	DisplayName      string                `json:"display_name"`
	Description      string                `json:"description"`
	Capabilities     []string              `json:"capabilities"`
	Responsibilities []string              `json:"responsibilities"`
	Authority        RoleAuthorityBoundary `json:"authority"`
	Reason           string                `json:"reason"`
	Instructions     string                `json:"instructions,omitempty"`
	Required         bool                  `json:"required"` // PM ve QA gibi silinemez çekirdek roller
}
```

#### Kullanıcı Ekip Düzenleme ve Onay UX Akışı:
1. **Önizleme Kartı (`AutonomousTeamPreviewCard`):**
   - Onaylanmış `ProjectSpecification` içindeki `ArchitectureContract.TargetPlatforms` alanına göre `teamprovision.Planner` önerilen ekibi oluşturur (`status = 'awaiting_configuration'`).
   - Kullanıcıya her ajan için: **Rol Adı**, **Neden Seçildiği (`reason`)**, **Sorumlulukları**, **Yazabileceği Dizinler (`allowed_write_globs`)**, **Runtime (Claude/Codex/Gemini/Antigravity)** ve **Model** seçimi gösterilir.
2. **İnteraktif Revizyon (`PUT /api/projects/{id}/autonomous/team/draft`):**
   - **Ajan Ekle (`+ Rol Ekle`):** Şablon kütüphanesinden (`security_auditor`, `documentation_agent`, `mobile_engineer` vb.) veya özel talimatla yeni ajan eklenir.
   - **Ajan Çıkar:** Çekirdek zorunlu roller (`product_manager`, `qa_engineer`) dışındaki roller çıkarılabilir.
   - **Yetki & Sorumluluk Düzenle:** Kullanıcının yaptığı her değişiklik `autonomous_project_team_draft.plan` ve `selections` kolonlarını günceller ve yeni `autonomous_project_team_selection_digest(selections)` değerini döner.
3. **HITL Onayı ve Instantiate (`POST /api/projects/{id}/autonomous/team/confirm`):**
   - İstek gövdesinde `selection_digest` zorunludur.
   - Tek bir PostgreSQL transaction'ı içinde:
     1. `autonomous_project_team_draft` durumu `'applied'` yapılır,
     2. `RecordApprovalTx` ile `subject_type='team_draft'` onayı kaydedilir,
     3. `teamprovision.Provisioner` yalnızca onaylanan roller için `agent` ve `autonomous_project_team_member` kayıtlarını oluşturur (**onay öncesi 0 ajan oluşturulur**).

---

## 4. Görev Dekompozisyonu & Dev $\rightarrow$ Test $\rightarrow$ Evidence $\rightarrow$ Human Review Döngüsü (Aşama 3 & 4)

### 4.1 Aşama 3: Görev Dekompozisyonu ve İnteraktif Plan Onay Kapısı (GATE-3)

1. **Atomik Görev Kırılımı:** Ekip onaylandıktan sonra PM ajanı onaylı `ProjectSpecification`'ı alarak Epik (`is_epic=true`) ve alt görevlerden (`parent_epic_key`) oluşan DAG planını üretir (`status = 'awaiting_approval'`).
2. **Çift Yönlü Kapsama Doğrulaması (`ValidateRequirementCoverage`):**
   - Her `SpecificationRequirement` için en az 1 `implementation` node'u ve en az 1 bağımsız `qa`/`review` node'u bulunmalıdır.
   - Epik olmayan her `implementation`, `migration`, `review` ve `qa` node'u en az 1 geçerli `requirement_id` taşımalıdır (boş `requirement_ids` reddedilir).
3. **Kullanıcı Plan Düzenleme Kapısı (`PATCH /api/projects/{id}/autonomous/plan/draft`):**
   - Kullanıcı, plan `awaiting_approval` durumundayken görev başlığını, açıklamasını, kabul kriterlerini (`acceptance_criteria`), önceliğini, atanacak rol ailesini (`required_role_family`) ve görev sıralamasını (`edges` / bağımlılıkları) UI üzerinden değiştirebilir, yeni görev ekleyebilir veya görev silebilir.
   - Her düzenleme sonrasında `ValidatePlan` + `ValidateRequirementCoverage` yeniden koşturulur ve `autonomous_project_plan_digest(plan_id)` güncellenir.
4. **Plan Onayı (`POST /api/projects/{id}/autonomous/plan/approve`):**
   - Kullanıcı güncel `plan_digest` ile onay verdiğinde `ApprovePlanTx` çalışır, `RecordApprovalTx` ile `subject_type='plan'` kaydedilir ve repo içindeki `docs/TASKS.md` dosyası oluşturulur.
   - `autonomous_project_plan_executable(plan_id)` artık `TRUE` döner ve `ensureProjectNodeIssue` yalnızca `ready` olan ilk dalga görevler için issue açar.

### 4.2 Aşama 4: Geliştirici ve Test Ajanı El Sıkışma Protokolü (Dev-Test-Evidence Handshake)

```mermaid
sequenceDiagram
    participant Dev as Developer Agent (Worktree)
    participant Orch as WorkflowRuntime / Orchestrator
    participant OCI as Daemon OCI Quality Runner
    participant QA as Independent QA Agent (Read-Only Code)
    participant Human as Kullanıcı (HITL Gate 4)
    participant MQ as MergeQueueWorker ('develop')

    Orch->>Dev: Görev Ataması + Pinned Contract + Acceptance Criteria
    Dev->>Dev: Kodlama + Birim Test + Git Commit (Task Worktree)
    Dev->>Orch: implementationHandoffOutput (CommitSHA, ChangedFiles, Diff, Tests)
    Orch->>Orch: Guardrail Kontrolü (AllowedWriteGlobs, NonGoal Linter, CommitSHA Doğrulama)
    alt Guardrail Başarısız
        Orch-->>Dev: Hata + İhlal Raporu (Görev 'in_progress' kalır)
    else Guardrail Başarılı
        Orch->>OCI: Deterministik Kalite Kapıları (build, unit_test, lint, typecheck)
        OCI-->>Orch: RunnerEvidence (exit_code, stdout, stderr, duration_ms, HMAC)
        alt Exit Code != 0
            Orch-->>Dev: Test/Build Hatası Logları (Görev 'in_progress'e döner)
        else Deterministik Kapılar Geçti
            Orch->>QA: Doğrulama Görevi (CommitSHA + Diff + AcceptanceCriteria + RunnerEvidence)
            QA->>QA: E2E / Playwright Senaryoları + Kabul Kriteri & Goal Alignment Denetimi
            QA-->>Orch: reviewVerdictOutput + Screenshots + DOM Traces + RequirementAttestations
            alt QA Verdict == 'changes_requested' veya GoalAlignment < 80
                Orch-->>Dev: Blocking Findings Listesi (Görev 'in_progress'e döner)
            else QA Verdict == 'approved'
                Orch->>Orch: Kanıt Paketini Mührüle (evidence_digest) -> node.status = 'awaiting_human_review'
                Orch->>Human: İnceleme Bildirimi (AutonomousDeliverableReviewCard)
                alt İnsan Reddeder (POST reject-deliverable)
                    Human-->>Orch: Red Gerekçesi (rationale)
                    Orch-->>Dev: İnsan Revizyon Talebi (Görev 'in_progress'e döner)
                else İnsan Onaylar (POST approve-deliverable + evidence_digest)
                    Human-->>Orch: Onay (RecordApprovalTx: subject_type='task_deliverable')
                    Orch->>MQ: ChangeSet 'ready_for_merge'
                    MQ->>MQ: 'develop' Dalına Merge + Entegrasyon Testi + TASKS.md [x] Sync
                    MQ-->>Orch: node.status = 'completed', issue.status = 'done'
                end
            end
        end
    end
```

### 4.3 Doğrulanabilir Kanıt Paketi (`TaskEvidenceBundle`) Veri Yapısı

Bir görevin `awaiting_human_review` aşamasına geçebilmesi için veritabanında (`autonomous_project_node_evidence` veya `autonomous_project_quality_gate_run` + `change_set` birleşimi) aşağıdaki kanıt paketinin eksiksiz oluşması ve `evidence_digest` (SHA-256) ile mühürlenmesi şarttır:

```go
type TaskEvidenceBundle struct {
	NodeID                  string                    `json:"node_id"`
	NodeKey                 string                    `json:"node_key"`
	IssueID                 string                    `json:"issue_id"`
	PlanRevision            int64                     `json:"plan_revision"`
	SpecRevision            int64                     `json:"spec_revision"`
	RequirementIDs          []string                  `json:"requirement_ids"`
	DeveloperHandoff        DeveloperEvidence         `json:"developer_handoff"`
	DeterministicGates      []DeterministicGateProof  `json:"deterministic_gates"`
	IndependentQAVerdict    QAVerificationProof       `json:"independent_qa_verdict"`
	GuardrailCheck          GuardrailVerification     `json:"guardrail_check"`
	EvidenceDigest          string                    `json:"evidence_digest"` // SHA-256 kanonik özet
}

type DeveloperEvidence struct {
	AgentID       string   `json:"agent_id"`
	CommitSHA     string   `json:"commit_sha"` // 40-char git SHA (repo'da varlığı doğrulanmış)
	WorktreeBranch string  `json:"worktree_branch"`
	ChangedFiles  []string `json:"changed_files"`
	DiffStat      string   `json:"diff_stat"`
	DiffPatch     string   `json:"diff_patch"` // Maksimum 64KB önizleme + tam blob ref
	Summary       string   `json:"summary"`
}

type DeterministicGateProof struct {
	GateType        string `json:"gate_type"` // "build" | "unit_test" | "lint" | "typecheck"
	RunnerType      string `json:"runner_type"` // "daemon_oci" | "webhook_oci"
	ExecutedCommand string `json:"executed_command"`
	ExitCode        int    `json:"exit_code"` // 0 olmak zorunda
	DurationMs      int64  `json:"duration_ms"`
	StdoutExcerpt   string `json:"stdout_excerpt"`
	StderrExcerpt   string `json:"stderr_excerpt"`
	HMACVerified    bool   `json:"hmac_verified"`
}

type QAVerificationProof struct {
	ReviewerAgentID         string              `json:"reviewer_agent_id"`
	Verdict                 string              `json:"verdict"` // "approved"
	GoalAlignmentScore      int                 `json:"goal_alignment_score"` // >= 80
	RequirementAttestations []string            `json:"requirement_attestations"`
	CriteriaChecklist       []CriterionCheck    `json:"criteria_checklist"`
	Screenshots             []BrowserScreenshot `json:"screenshots,omitempty"`
	PlaywrightTraceRef      string              `json:"playwright_trace_ref,omitempty"`
}

type CriterionCheck struct {
	Criterion string `json:"criterion"`
	Passed    bool   `json:"passed"`
	ProofRef  string `json:"proof_ref"` // Test adı veya ekran görüntüsü referansı
}
```

### 4.4 Görev Kapanış Kontrol Listesi ve Adaptif İnsan Onayı (`RequiresHumanReview` Politikası)
Bir görevin (`autonomous_project_plan_node` ve bağlı `issue`) `"completed"` / `"done"` statüsüne geçebilmesi için SQL seviyesinde kontrol edilen **7 Değişmez Kural**:
1. `DeveloperEvidence.CommitSHA` geçerli bir 40 karakterlik Git SHA olmalı ve worktree'de mevcut olmalıdır.
2. Değiştirilen tüm dosyalar (`ChangedFiles`), ajanın `RoleAuthorityBoundary.AllowedWriteGlobs` sınırları içinde olmalıdır.
3. Tüm zorunlu `DeterministicGates` (`build`, `unit_test`, `lint`) `exit_code = 0` ve `status = 'passed'` olmalıdır.
4. `ReviewerAgentID != DeveloperEvidence.AgentID` olmalıdır (kendi kodunu test etme yasağı).
5. `IndependentQAVerdict.Verdict == 'approved'` ve `GoalAlignmentScore >= 80` olmalıdır.
6. **Büyüklük ve Risk Bazlı Adaptif Onay (`RequiresHumanReview`):**
   - **Küçük / Kozmetik Görevler (Otomatik Geçiş):** Eğer `node.Risk == 'low'` VE `node.IsEpic == false` VE `node.Kind NOT IN ('migration', 'deployment')` VE değişen dosya sayısı $\le 3$ / satır farkı $\le 120$ ise (örn. *"buton rengi kırmızı olsun"*, küçük stil/metin düzeltmeleri), insanı gereksiz test yüküyle yormamak için QA onayının hemen ardından `RecordApprovalTx(actor_type='system', policy_ref='qa_verified_low_risk_auto_merge')` otomatik yazılır ve doğrudan merge kuyruğuna geçilir.
   - **Kapsamlı Feature / Epik / Yüksek Riskli Görevler (Zorunlu İnsan Onayı):** Eğer görev bir **Feature / Epik (`IsEpic == true`)** ise, `Risk IN ('medium', 'high', 'critical')` ise, veritabanı şeması / API kontratı değiştiriyorsa veya çoklu modüle dokunuyorsa (`ChangedFiles > 3` veya `DiffLines > 120`), görev `awaiting_human_review` durumuna geçer ve `autonomous_project_approval_event` tablosunda `actor_type = 'human'`, `subject_type = 'task_deliverable'` onayı olmadan **asla** kapanamaz.
7. `MergeQueueWorker` ilgili `CommitSHA`'yı projenin `develop` entegrasyon dalına fast-forward/merge etmiş olmalıdır.

---

## 5. Çift Yönlü Senkronizasyon Motoru (Bidirectional Sync Engine — Aşama 5)

### 5.1 Kanonik Dosya Haritası (Canonical Repo Document Layout)
Proje kodlaması başlamadan önce (GATE-1 ve GATE-3 onaylarıyla birlikte), projenin bağlı olduğu yerel dizin (`local_directory`) veya Git reposunda aşağıdaki dosyalar deterministik bir formatla **ikinci bir onay sorulmadan otomatik** oluşturulur ve eşitlenir:

| Repo Dosyası | Eşitlendiği Multica DB Tabloları | İçerik ve Yapı |
|---|---|---|
| `docs/PRD.md` | `autonomous_project_specification_revision` (Head) | YAML Frontmatter (`multica_project_id`, `spec_revision`, `spec_digest`) + Hedef, Personalar, Scope In, **Scope Out (Non-Goals)**, MVP Gereksinimleri (`REQ-001..N`), DoD. |
| `docs/ARCHITECTURE.md` | `autonomous_project_specification_revision` + `autonomous_project_brain_memory` (`type='architecture_decision'`) | Hedef Platformlar, Teknoloji Yığını, Dizin Yapısı, Yasaklı Bağımlılıklar (`ForbiddenDeps`), Aktif ADR'ler ve Ekip Rol/Yetki Matrisi. |
| `docs/TASKS.md` | `autonomous_project_plan` + `autonomous_project_plan_node` + `issue` | YAML Frontmatter (`plan_id`, `plan_revision`, `plan_digest`) + Epik başlıkları altında görevler (`- [ ]` / `- [x]`), `node_key`, `requirement_ids`, `risk_level`, kabul kriterleri ve kanıt commit SHA'ları. |
| `.multica/contract.lock.json` | `autonomous_project_approval_event` + `specification_head` + `plan` | Makine tarafından okunan, kriptografik özetleri (`spec_digest`, `team_digest`, `plan_digest`) ve değişmez kuralları tutan kilit dosyası. |

### 5.2 Çift Yönlü Eşitleme Mimarisi (Sıfır Ek Onaylı Platform $\leftrightarrow$ Disk Senkronizasyonu)

> [!IMPORTANT]
> **Temel Prensip (Sıfır Onay Sürtünmesi):** Kullanıcı Multica arayüzünde bir PRD, Mimari veya Görev Planı onayladığında (`GATE-1..4`), diske yazmak için **asla tekrar onay istenmez**; değişiklik anında diske yazılır. Aynı şekilde proje sahibi kendi bilgisayarındaki IDE'de `docs/PRD.md`, `ARCHITECTURE.md` veya `TASKS.md` dosyasını düzenleyip kaydettiğinde, bu işlem doğrudan proje sahibinin iradesi kabul edilerek **ekstra onay kartı açmadan** Multica veritabanına uygulanır ve ledger'a `actor_type='human'`, `source_endpoint='daemon:doc_sync'` olarak kaydedilir.

```mermaid
flowchart TB
    subgraph Platform["Multica Platform (PostgreSQL + Go Backend)"]
        DB[(PostgreSQL SSOT\nSpec + Plan + Ledger + Brain)]
        Outbox[Sync Outbox Queue\nautonomous_project_doc_sync_outbox]
        Reconciler[DocSyncReconciler\nprojectorchestration/docsync.go]
    end

    subgraph Daemon["Multica Local Daemon (server/internal/daemon)"]
        Writer[Atomic Doc Writer\nOnay Sorulmadan Anında Yazım]
        Watcher[Fsnotify + Git Hook Watcher\nDebounce 500ms + Echo Suppression]
    end

    subgraph Disk["Proje Dosya Sistemi (Git Repo / local_directory)"]
        PRD["docs/PRD.md"]
        ARCH["docs/ARCHITECTURE.md"]
        TASKS["docs/TASKS.md"]
        LOCK[".multica/contract.lock.json"]
    end

    DB -->|"1. Multica'da Onay/Güncelleme (Tx Commit)"| Outbox
    Outbox -->|"2. WS RPC: daemon.doc_sync.write (Sıfır Onay)"| Writer
    Writer -->|"3. Atomik Rename + Digest Kaydı"| PRD & ARCH & TASKS & LOCK

    PRD & ARCH & TASKS -->|"4. Kullanıcı IDE'de Dosyayı Kaydeder"| Watcher
    Watcher -->|"5. SHA-256 != LastWrittenDigest"| Reconciler
    Reconciler -->|"6. Otomatik DB Güncelleme + Ledger Kaydı (Sıfır Onay)"| DB
```

### 5.3 Garantili Teslimat (Transactional Outbox) ve Döngü Önleme (Echo Suppression)
1. **Platform $\rightarrow$ Disk (Multica'da Onay Verildiğinde — Sıfır Ek Onay):**
   - Kullanıcı Multica UI'da Spec, Ekip, Plan veya Görev onayladığında **aynı veritabanı transaction'ı içinde** `autonomous_project_doc_sync_outbox` tablosuna `sync_event` düşülür.
   - Daemon çevrimiçi olduğunda kullanıcıya hiçbir soru sormadan dosyaları `.multica-tmp-*` üzerinden `os.Rename` ile atomik olarak diske yazar ve `last_written_digest` değerini günceller.
   - Daemon o an kapalıysa, açıldığı ilk saniyede (`daemon/reconcile.go`) outbox kuyruğunu sırasıyla diske uygular.
2. **Disk $\rightarrow$ Platform (Kullanıcı Diskte Dosya Kaydettiğinde — Sıfır Ek Onay):**
   - Daemon üzerindeki `DocSyncWatcher`, `docs/PRD.md`, `docs/ARCHITECTURE.md` ve `docs/TASKS.md` dosyalarını izler (500ms debounce).
   - **Echo Suppression:** Dosyanın yeni SHA-256 özeti, daemon'un en son yazdığı `last_written_digest` ile aynıysa olay yoksayılır (sonsuz döngü oluşmaz).
   - Özeti farklıysa ve değişiklik kullanıcının ana çalışma dizininde (`local_directory`) yapıldıysa, daemon farkı sunucuya (`POST /api/projects/{id}/autonomous/doc-sync/ingest`) iletir; sunucu yeni revizyonu oluşturup daemon'un sahibi olan kullanıcı adına (`actor_type='human'`) otomatik onaylar ve Multica UI anında (WebSocket üzerinden) güncellenir.

### 5.4 Güvenlik Sınırı ve Eşzamanlı Düzenleme Çakışması
- **Ajan Worktree Koruması:** Geliştirici ajanların kendi izole görev worktree'lerinde (`AllowedWriteGlobs` dışında) `docs/PRD.md` veya `.multica/contract.lock.json` dosyalarını değiştirmesi `GuardrailLinter` tarafından engellenir; yalnızca kullanıcının ana dizinindeki (`local_directory`) değişiklikler doğrudan yetkili kabul edilir.
- **Eşzamanlı Düzenleme (3-Way Auto-Merge):** Kullanıcı aynı anda hem Multica UI'da hem de IDE'de farklı bölümleri düzenlediyse sistem 3-yollu otomatik birleştirme (`3-way section merge`) yapar. Yalnızca aynı satır birbiriyle çelişirse kullanıcıya hangi versiyonun korunacağını soran küçük bir çakışma bildirimi gösterilir.

---

## 6. Context Drift, Halüsinasyon ve Kural Aşınması Koruması (Aşama 6)

Uzun süreli projelerde LLM'lerin bağlam penceresi doldukça ilk alınan kararları unutmasını veya ezmesini engellemek için **4 Katmanlı Savunma Mimarisi (Defense-in-Depth Guardrails)** uygulanır:

```mermaid
flowchart LR
    subgraph L1["Katman 1: Pinned Invariant Header"]
        Pin["Asla Budanmayan Sözleşme Bloğu\n(Goal + NonGoals + Constraints + AllowedGlobs)\nHer Ajan Çağrısının İlk 1500 Token'ı"]
    end

    subgraph L2["Katman 2: Hiyerarşik Hafıza & Checkpoint"]
        Mem["ContextCompiler + pgvector RRF\n+ Epik Bazlı MemoryCheckpoint\n(Eski Sohbetleri Budar, Kararları Korur)"]
    end

    subgraph L3["Katman 3: Pre-Handoff Deterministik Linter"]
        Lint["Worktree Diff & AST Guardrail\n1. AllowedWriteGlobs Kontrolü\n2. ForbiddenDeps Kontrolü\n3. NonGoal / Contract Linter"]
    end

    subgraph L4["Katman 4: Bağımsız GoalDriftAuditor"]
        Audit["Her Görevde + %25/%50/%75/%100 Checkpoint'te\nRequirementAttestations + GoalAlignmentScore >= 80"]
    end

    L1 --> L2 --> L3 --> L4
```

### 6.1 Katman 1: Asla Budanmayan Değişmez Sözleşme Başlığı (Pinned Invariant Envelope)
[`projectorchestration/context_compiler.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/context_compiler.go) içindeki token bütçeleyicisi güncellenir:
- Her ajan görevine (`agent_task_queue`) enjekte edilen sistem isteminin (system prompt) en üstünde **`[IMMUTABLE PROJECT CONTRACT — DO NOT VIOLATE]`** bloğu yer alır.
- Bu blok şunları içerir:
  1. `SpecRevision` ve `SpecDigest`
  2. `Goal` ve `Constraints` (Değişmez teknik kurallar)
  3. `NonGoals` (Kesinlikle yapılmayacaklar — Scope Out)
  4. `ArchitectureContract.ForbiddenDeps` (Yasaklı paketler/kütüphaneler)
  5. Görevin bağlı olduğu `RequirementIDs` tam metinleri ve kabul kriterleri
  6. Ajanın `RoleAuthorityBoundary.AllowedWriteGlobs` dosya yazma sınırları
- **Fail-Closed Kuralı:** Eğer bu Pinned Invariant bloğu token bütçesine sığmazsa veya eksikse `ErrAuthoritativeContextTruncated` fırlatılır ve görev **asla başlatılmaz** (sessizce kırpılması yasaktır).

### 6.2 Katman 2: Bağlam Budama (Context Pruning) ve Epik Hafıza Noktaları (`MemoryCheckpoint`)
- Ajanlar tüm proje geçmişini veya diğer görevlerin ham sohbet loglarını bağlam penceresine **almaz** (her görev temiz ve izole bir görev oturumuyla başlar).
- Önceki görevlerden yalnızca yapılandırılmış [`durableHandoffEnvelope`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/workflowruntime/contracts.go#L67-L84) özetleri (`Decisions`, `ArchitectureChoices`, `ChangedFiles`) ve `autonomous_project_brain_memory` tablosundaki onaylı mimari kararlar (Hibrit BM25 + `pgvector` HNSW RRF araması ile en alakalı 10 kayıt) enjekte edilir.
- Her Epik tamamlandığında `BrainExecutor` bir **`MemoryCheckpoint`** (sıkıştırılmış mimari durum özeti) üretir; sonraki epikler ham geçmiş yerine bu checkpoint'i okur.

### 6.3 Katman 3: Pre-Handoff Deterministik Kural Doğrulayıcı (`GuardrailLinter`)
Geliştirici ajan görevi bitirip handoff verdiğinde, daha QA ajanına bile gitmeden Go backend/daemon tarafında deterministik olarak şu kontroller çalışır:
1. **Path Boundary Guard:** `git diff --name-only` çıktısındaki her dosya, ajanın `AllowedWriteGlobs` listesiyle eşleşmelidir. Ayrıca hiçbir geliştirici ajan `.multica/contract.lock.json` veya `docs/PRD.md` dosyasını doğrudan değiştiremez.
2. **Forbidden Dependency Guard:** `package.json`, `go.mod`, `pyproject.toml` veya `Cargo.toml` değişmişse, eklenen paketler `ArchitectureContract.ForbiddenDeps` listesine karşı kontrol edilir.
3. **Protected Test Guard:** Geliştirici ajan, mevcut geçen testleri silerek veya `.skip` ekleyerek testi geçiremez; QA ajanının yazdığı test dosyalarını değiştiremez.

### 6.4 Katman 4: Sürekli Hedef Sapması Denetçisi (`GoalDriftAuditor`)
- Mevcut [`goal_drift_auditor.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/workflowruntime/goal_drift_auditor.go) her görev incelemesinde (`reviewVerdictOutput`) ve her %25 ilerleme eşiğinde (`25%`, `50%`, `75%`, `100%`) çalıştırılır.
- Denetçi, yapılan kod değişikliğini doğrudan kanonik `goalReviewContext` (`Goal`, `NonGoals`, `Requirements`) ile karşılaştırır.
- Eğer `GoalAlignmentScore < 80` ise veya `NonGoals` listesindeki bir maddenin ihlal edildiği tespit edilirse, inceleme otomatik olarak `changes_requested` durumuna düşer ve `autonomous_project_escalation` tablosunda `goal_drift_detected` uyarısı açılır.

---

## 7. Adım Adım Uygulama Yol Haritası (Implementation Phases & Milestones)

> [!NOTE]
> `docs/kapi-kayit-analiz-ve-uygulama-plani.md` içerisindeki temel KAPI/KAYIT altyapısı (`migrations/610..619`, `approval_ledger.go`, `autonomous_project_plan_executable`) halihazırda kod tabanında mevcuttur. Aşağıdaki yol haritası, bu temelin üzerine **6 aşamalı yeni yaşam döngüsünü** eksiksiz inşa eden uygulama fazlarıdır.

### Faz 1: İnteraktif Ön Projelendirme & Keşif Diyaloğu (Aşama 1)
- **Veritabanı (`migrations/620..621`):**
  - `autonomous_project_scoping_state` tablosu (veya `autonomous_project_bootstrap` genişletmesi): `readiness_score`, `missing_dimensions`, `turn_count`, `draft_spec` JSONB.
  - `CONCURRENTLY` indeks: `idx_scoping_state_project` (ayrı tek ifadeli migration dosyasında, FK yok).
- **Backend (`server/internal/`):**
  - [`projectorchestration/change_model.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/change_model.go): `ProjectSpecification` içine `Personas`, `ScopeIn`, `DeferredFeatures`, `ArchitectureContract` alanlarının ve `ProjectLeaderDiscoveryPrompt` şemasının eklenmesi.
  - [`workflowruntime/project_leader_executor.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/workflowruntime/project_leader_executor.go): Ham fikir geldiğinde `ReadinessScore < 85` ise doğrudan planlamaya geçmeyip çok turlu keşif sorularını döndüren `ScopingEngine` akışı.
- **Frontend (`packages/core` & `packages/views`):**
  - `packages/core/api/schemas.ts`: Keşif soruları ve zenginleştirilmiş PRD Zod şemaları.
  - `packages/views/projects/components/autonomous-scoping-wizard.tsx`: Kullanıcının PM ajanıyla soru-cevap yaptığı, önerilen yanıt çiplerini seçebildiği ve sonunda üretilen PRD Sözleşmesini (`AutonomousSpecificationApprovalCard`) onayladığı bileşen.

### Faz 2: Dinamik Ekip Kompozisyonu, Yetki Matrisi ve Kullanıcı Düzenleme Kapısı (Aşama 2)
- **Veritabanı (`migrations/622..623`):**
  - `autonomous_project_team_member` tablosuna `authority_boundary JSONB NOT NULL DEFAULT '{}'::jsonb` kolonu eklenmesi.
- **Backend (`server/internal/`):**
  - [`teamprovision/planner.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/teamprovision/planner.go) & [`draft.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/teamprovision/draft.go): `RoleAuthorityBoundary` (`AllowedWriteGlobs`, `ForbiddenGlobs`, `CanApproveQA`) tanımlarının ve `documentation_agent` rolünün eklenmesi.
  - [`handler/project_autonomous.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/handler/project_autonomous.go): `PUT /api/projects/{id}/autonomous/team/draft` endpoint'i (kullanıcının taslak ekibe ajan eklemesi, çıkarması, yetki/sorumluluk düzenlemesi ve `Separation of Duties` doğrulaması).
- **Frontend (`packages/views/projects/`):**
  - `autonomous-team-composer-card.tsx`: Ekip önizleme matrisi, `+ Ajan Ekle` / `Çıkar` kontrolleri, yetki dizinleri (`AllowedWriteGlobs`) rozetleri ve `Onayla & Ekibi Başlat` (GATE-2) aksiyonu.

### Faz 3: İnteraktif Görev Ağacı (DAG) Düzenleme Kapısı (Aşama 3)
- **Backend (`server/internal/`):**
  - [`projectorchestration/plan_lifecycle.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/plan_lifecycle.go) & `plan_gate.go`: Plan `awaiting_approval` durumundayken kullanıcının görev eklemesi, silmesi, sıralama/bağımlılık değiştirmesi ve kabul kriteri güncellemesi için `MutateDraftPlanTx` fonksiyonu.
  - [`handler/project_autonomous.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/handler/project_autonomous.go): `PATCH /api/projects/{id}/autonomous/plan/draft` endpoint'i (her düzenlemede `ValidateRequirementCoverage` ve `autonomous_project_plan_digest` yeniden hesaplanır).
- **Frontend (`packages/views/projects/`):**
  - [`autonomous-plan-approval-card.tsx`](file:///Users/caglar/Desktop/Frontend/multica/packages/views/projects/components/autonomous-plan-approval-card.tsx) genişletmesi: Görev listesi üzerinde satır içi düzenleme, görev ekleme/silme, bağımlılık sıralama ve `PlanDigest` onay kapısı (GATE-3).

### Faz 4: Adaptif Dev $\rightarrow$ Test $\rightarrow$ Evidence $\rightarrow$ Human Review Döngüsü (Aşama 4)
- **Veritabanı (`migrations/624..626`):**
  - `autonomous_project_plan_node` durumlarına `'awaiting_human_review'` eklenmesi ve `evidence_bundle JSONB`, `evidence_digest TEXT`, `human_review_required BOOLEAN` kolonları.
  - `autonomous_project_approval_event` tablosundaki `subject_type` CHECK kısıtına `'task_deliverable'` eklenmesi ve `autonomous_project_node_evidence_digest(node_id)` SQL fonksiyonu.
- **Backend (`server/internal/`):**
  - [`workflowruntime/phase2_quality.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/workflowruntime/phase2_quality.go) & [`project_orchestrator.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/workflowruntime/project_orchestrator.go): QA ajanı `approved` verdiğinde `RequiresHumanReview(node, diffStats)` çalıştırılır:
    - Küçük/kozmetik (`RiskLow`, $\le 3$ dosya / $\le 120$ satır) görevler `RecordApprovalTx(actor_type='system', policy_ref='qa_verified_low_risk_auto_merge')` ile doğrudan `merge_queued` durumuna geçer.
    - Kapsamlı feature, epik ve orta/yüksek riskli görevler `TaskEvidenceBundle` mühürlenerek `awaiting_human_review` durumuna geçer.
  - `POST /api/projects/{id}/autonomous/nodes/{nodeId}/approve-deliverable` ve `reject-deliverable` endpoint'leri (`RecordApprovalTx` ile entegre).
- **Frontend (`packages/views/projects/`):**
  - [`quality-gate-evidence-card.tsx`](file:///Users/caglar/Desktop/Frontend/multica/packages/views/projects/components/quality-gate-evidence-card.tsx) & `autonomous-deliverable-review-card.tsx`: Git diff özeti, OCI test logları, Playwright ekran görüntüleri, kabul kriterleri tik listesi ve kapsamlı feature görevleri için **İnsan Onay / Red (Revizyon İste)** butonları (GATE-4).

### Faz 5: Sıfır Onay Sürtünmeli Çift Yönlü Dokümantasyon & Durum Senkronizasyon Motoru (Aşama 5)
- **Veritabanı (`migrations/627..629`):**
  - `autonomous_project_doc_sync_state` (dosya bazlı `last_synced_digest`, `last_spec_revision`, `last_plan_revision`, `sync_status`) ve `autonomous_project_doc_sync_outbox` tabloları (+ `CONCURRENTLY` indeksler).
- **Backend & Daemon (`server/internal/projectorchestration/docsync.go` & `server/internal/daemon/docsync_watcher.go`):**
  - `RenderCanonicalDocs`: DB'deki onaylı Spec, Mimari ve Plan durumundan ekstra onay sormadan deterministik `docs/PRD.md`, `docs/ARCHITECTURE.md`, `docs/TASKS.md` ve `.multica/contract.lock.json` üretimi ve anında diske yazımı.
  - Daemon `DocSyncWatcher`: Yerel dizindeki (`local_directory`) doküman değişikliklerini yakalayıp Echo Suppression ile sunucuya ileten ve kullanıcıya tekrar onay sormadan doğrudan DB'yi + onay ledger'ını güncelleyen çift yönlü motor.
- **Frontend (`packages/views/projects/`):**
  - Proje başlığında canlı **`Doc Sync: Synced / Syncing`** durum göstergesi.

### Faz 6: Context Drift & Guardrail Sertleştirmesi (Aşama 6)
- **Backend (`server/internal/projectorchestration/` & `workflowruntime/`):**
  - [`context_compiler.go`](file:///Users/caglar/Desktop/Frontend/multica/server/internal/projectorchestration/context_compiler.go): `PinnedInvariantHeader` (`Goal`, `NonGoals`, `Constraints`, `ForbiddenDeps`, `AllowedWriteGlobs`) zorunluluğu.
  - `guardrails.go`: Handoff öncesi `VerifyWorktreeGuardrails` (dosya yazma sınırları, yasaklı bağımlılıklar, silinen test kontrolü ve doküman kilidi).
  - Epik tamamlandığında otomatik `MemoryCheckpoint` sentezi ve uçtan uca entegrasyon testleri (`GATES.md` doğrulaması).

---

## 8. Doğrulama Kapıları (Acceptance Gates Özeti)

| Gate ID | Doğrulanan Değişmez (Invariant) | Hedef Test / Komut |
|---|---|---|
| **G-SCOPE** | Ham fikirle gelen projede `ReadinessScore < 85` ve insan onaylı `specification_revision` olmadan ekip/plan aşamasına geçilemez. | `go test ./internal/projectorchestration ./internal/handler ./internal/workflowruntime -run 'Test(AssessScopingRequiresReadinessThreshold|ProjectPlanApprovalRequiresApprovedSpecification|StartProjectPlanningRequiresApprovedSpecification|ProjectRestartRequiresApprovedSpecification)'` |
| **G-TEAM** | Kullanıcı ekibi düzenleyip `team_selection_digest` ile onaylamadan hiçbir `agent` oluşturulmaz; zorunlu QA rolü korunur ve planda en az bir QA/Review doğrulama rolü kalır. | `go test ./internal/teamprovision ./internal/handler -run 'Test(BuildControlledTeamDeltaDefaultsToAddOnly|ValidateExplicitTeamDeltaRemovalRequiresApproval|UpdateProjectAutonomousTeamDraftPersistsPlanAndSelectionDigest)'` |
| **G-PLAN** | Kullanıcı `awaiting_approval` plan üzerinde görev ekleyip/çıkarabilir; çift yönlü `requirement <-> node` kapsaması ve insan onayı olmadan issue açılamaz. | `go test ./internal/projectorchestration ./internal/handler -run 'Test(RequirementCoverageRequiresImplementationAndIndependentVerification|UpdateProjectAutonomousPlanDraftPersistsEditableNodesAndEdges|ProjectPlanApprovalRequiresApprovedSpecification)'` |
| **G-EVIDENCE** | Küçük/düşük riskli görevler bağımsız QA kanıtıyla otomatik merge olurken; kapsamlı feature/epik/orta-yüksek riskli görevler İnsan `task_deliverable` onayı olmadan `completed` / `done` olamaz. | `go test ./internal/projectorchestration ./internal/workflowruntime -run 'Test(AdaptiveTaskEvidenceGateDBBacked|SealTaskEvidenceRequiresIndependentQAAndPassingGates|ReviewedTaskEvidenceProducerSealsPersistedQAEvidence)'` |
| **G-DOCSYNC** | Multica'da onaylanan her karar ve diskte yapılan her kullanıcı düzenlemesi, ikinci bir onay sorulmadan iki yönlü (`PRD.md`, `ARCHITECTURE.md`, `TASKS.md` $\leftrightarrow$ DB) anında eşitlenir. | `go test ./internal/handler ./internal/daemon -run 'Test(ProjectDocSyncFilesystemHTTPDatabaseRoundTrip|ProjectDocSyncWatcherDebouncesCanonicalFiles|WriteCanonicalDocumentsPreservesUnsyncedUserEdits)'` |
| **G-DRIFT** | Ajan yetkisiz dizine (`AllowedWriteGlobs` dışı) yazarsa, eklenen patch kanonik `NonGoals` maddesini tekrarlarsa, QA'nın birleştirilmiş test dosyasını değiştirirse veya `ForbiddenDeps` kuralını ihlal ederse handoff deterministik olarak reddedilir. | `go test ./internal/projectorchestration ./internal/workflowruntime -run 'Test(VerifyCommittedDiffGuardrailsEnforcesNonGoalsAndQATestOwnership|PinnedAuthorityBoundaryIsRequiredAndIncluded)'` |
