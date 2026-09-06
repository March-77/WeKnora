package service

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/database"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// Opt-in integration: real Redis/asynq, SQL migrations, evaluation worker,
// recorder and KB deletion worker. Only indexing/model inference are synthetic.
// No model factory or external model endpoint is installed in this harness.
func TestEvaluationWorkerRecoveryWithRedis(t *testing.T) {
	addr := os.Getenv("EVALOPS_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set EVALOPS_TEST_REDIS_ADDR to an isolated loopback Redis")
	}
	host, _, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	require.Contains(t, []string{"127.0.0.1", "localhost", "::1"}, host)
	for _, mode := range []string{"rag", "retrieval", "model-drift"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			queue := "evalops-test-" + uuid.NewString()
			t.Cleanup(func() {
				// Inspector.DeleteQueue refuses crashed active tasks even with force.
				// Both subprocesses have exited: remove only this UUID queue's keys.
				client := redis.NewClient(&redis.Options{Addr: addr})
				defer client.Close()
				ctx := context.Background()
				keys, err := client.Keys(ctx, "asynq:{"+queue+"}:*").Result()
				require.NoError(t, err)
				if len(keys) > 0 {
					require.NoError(t, client.Del(ctx, keys...).Err())
				}
				require.NoError(t, client.SRem(ctx, "asynq:queues", queue).Err())
			})
			root, err := filepath.Abs(filepath.Join("..", "..", ".."))
			require.NoError(t, err)
			for _, phase := range []string{"crash", "resume"} {
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestEvaluationWorkerProcessHelper$", "-test.v")
				cmd.Dir = root
				cmd.Env = append(os.Environ(), "EVALOPS_WORKER_PHASE="+phase, "EVALOPS_WORKER_DIR="+dir, "EVALOPS_WORKER_QUEUE="+queue, "EVALOPS_WORKER_MODE="+mode, "RETRIEVE_DRIVER=")
				output, err := cmd.CombinedOutput()
				cancel()
				t.Logf("%s/%s:\n%s", mode, phase, output)
				if phase == "crash" {
					var exit *exec.ExitError
					require.ErrorAs(t, err, &exit)
					require.Equal(t, 23, exit.ExitCode(), "exit after checkpoint commit, before case terminal write")
				} else {
					require.NoError(t, err)
				}
			}
		})
	}
}

func TestEvaluationWorkerProcessHelper(t *testing.T) {
	phase := os.Getenv("EVALOPS_WORKER_PHASE")
	if phase == "" {
		t.Skip("subprocess helper")
	}
	dir, mode := os.Getenv("EVALOPS_WORKER_DIR"), os.Getenv("EVALOPS_WORKER_MODE")
	path := filepath.Join(dir, "worker.db")
	require.NoError(t, database.RunMigrationsWithOptions("sqlite3://unused", database.MigrationOptions{SQLiteDBPath: path}))
	db, err := gorm.Open(sqlite.Open(path+"?_busy_timeout=5000"), &gorm.Config{})
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	connection.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	repo := repository.NewEvaluationRepository(db)
	ledger := repository.NewModelCallRepository(db)
	recorder := NewModelCallRecorder(ledger, ModelCallRecorderConfig{})
	t.Cleanup(func() { require.NoError(t, recorder.Close(context.Background())) })
	previous := modelcall.SetDefaultRecorder(recorder)
	t.Cleanup(func() { modelcall.SetDefaultRecorder(previous) })
	models := &workerTestModels{drift: phase == "resume" && mode == "model-drift"}
	redis := asynq.RedisClientOpt{Addr: os.Getenv("EVALOPS_TEST_REDIS_ADDR")}
	client := asynq.NewClient(redis)
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	enqueuer := workerTestEnqueuer{client, os.Getenv("EVALOPS_WORKER_QUEUE")}
	kb := &knowledgeBaseService{repo: repository.NewKnowledgeBaseRepository(db), kgRepo: repository.NewKnowledgeRepository(db), chunkRepo: repository.NewChunkRepository(db), modelService: models, asynqClient: enqueuer, fileSvc: workerTestFiles{}}
	service := &EvaluationService{config: &config.Config{Conversation: &config.ConversationConfig{Summary: &config.SummaryConfig{}}}, modelService: models, tenantService: workerTestTenants{}, evaluationRepository: &workerCrashRepository{EvaluationRepository: repo, phase: phase}, taskEnqueuer: enqueuer,
		knowledgeBaseService: kb, knowledgeService: &workerTestKnowledge{db: db, dir: dir}, sessionService: &workerTestSession{mode: mode}, modelCallQuery: NewModelCallQueryService(ledger)}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(73))
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, &types.Tenant{ID: 73})
	var run *types.EvaluationRun
	if phase == "crash" {
		metadata := map[string]any{}
		if mode == "retrieval" {
			metadata["task"] = "retrieval"
		}
		request := &types.EvaluationCreateRunRequest{Config: types.EvaluationBenchmarkConfig{
			Version: 1, Name: "synthetic worker recovery", Dataset: types.EvaluationDatasetConfig{Path: "synthetic.jsonl", Format: "jsonl", SHA256: strings.Repeat("a", 64)},
			KnowledgeBase: types.EvaluationKnowledgeBaseConfig{Fixtures: "synthetic-fixtures.jsonl", FixtureSHA256: strings.Repeat("b", 64), EmbeddingRef: "embed", Chunking: types.EvaluationChunkingConfig{Size: 128, Strategy: "recursive"}},
			Generation:    types.EvaluationGenerationConfig{ModelRef: "chat", Prompt: "synthetic", ContextTemplate: "{{query}} {{contexts}}", PromptVersion: "synthetic-v1", MaxTokens: 32},
			Retrieval:     types.EvaluationRetrievalConfig{TopK: 1}, Metrics: []string{"recall"}, Budget: &types.EvaluationBudget{MaxCalls: 4, MaxInputBytes: 1024, MaxOutputTokens: 32},
		}, DatasetHash: strings.Repeat("a", 64), FixtureHash: strings.Repeat("b", 64), Fixtures: []types.EvaluationFixture{{ID: "p1", Content: "synthetic evidence"}}, DatasetCases: []types.EvaluationDatasetCase{
			{CaseKey: "first", Question: "synthetic one", ExpectedAnswer: "synthetic", RelevantPassageIDs: []string{"p1"}, Metadata: metadata},
			{CaseKey: "second", Question: "synthetic two", ExpectedAnswer: "synthetic", RelevantPassageIDs: []string{"p1"}, Metadata: metadata},
		}}
		run, err = service.CreateRun(ctx, request)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "run-id"), []byte(run.ID), 0o600))
	} else {
		id, err := os.ReadFile(filepath.Join(dir, "run-id"))
		require.NoError(t, err)
		run, err = repo.GetRun(ctx, 73, string(id))
		require.NoError(t, err)
		require.Equal(t, 1, run.Attempt)
		require.Equal(t, 1, run.CompletedCases)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "old-owner"), []byte(run.LeaseOwner), 0o600))
		// Advance the persisted lease clock instead of waiting fifteen minutes.
		expired := time.Now().UTC().Add(-time.Minute)
		require.NoError(t, db.Model(&types.EvaluationRun{}).Where("id = ?", run.ID).Updates(map[string]any{"lease_expires_at": expired, "temporary_resource_lease_expires_at": expired}).Error)
		require.NoError(t, db.Model(&types.EvaluationCase{}).Where("run_id = ? AND status = ?", run.ID, types.EvaluationCaseStatusRunning).Update("lease_expires_at", expired).Error)
		require.NoError(t, service.RecoverRuns(context.Background()))
		// A repeated scan must not duplicate this recovery generation in Redis.
		require.NoError(t, service.RecoverRuns(context.Background()))
	}
	server := asynq.NewServer(redis, asynq.Config{Concurrency: 1, Queues: map[string]int{enqueuer.queue: 1}, TaskCheckInterval: 20 * time.Millisecond, ShutdownTimeout: time.Second})
	mux := asynq.NewServeMux()
	mux.HandleFunc(types.TypeEvaluationRun, service.ProcessEvaluationRun)
	mux.HandleFunc(types.TypeKBDelete, kb.ProcessKBDelete)
	require.NoError(t, server.Start(mux))
	t.Cleanup(server.Shutdown)
	require.Eventually(t, func() bool {
		current, err := repo.GetRun(ctx, 73, run.ID)
		return err == nil && current.Status.Terminal()
	}, 30*time.Second, 20*time.Millisecond)
	require.NotEqual(t, "crash", phase, "the crash hook was not reached")
	run, err = repo.GetRun(ctx, 73, run.ID)
	require.NoError(t, err)
	if mode == "model-drift" {
		require.Equal(t, types.EvaluationRunStatusFailed, run.Status)
		require.Contains(t, run.ErrorMessage, "model configuration changed")
	} else {
		require.Equal(t, types.EvaluationRunStatusSucceeded, run.Status, run.ErrorMessage)
		require.Equal(t, 2, run.CompletedCases)
	}
	require.Equal(t, 2, run.Attempt)
	cases, err := repo.ListCases(ctx, 73, run.ID)
	require.NoError(t, err)
	require.Equal(t, 1, cases[0].Attempt, "completed case must never replay")
	for _, item := range cases {
		count, err := ledger.Count(ctx, 73, types.ModelCallFilter{RunID: run.ID, CaseID: item.ID})
		require.NoError(t, err)
		require.EqualValues(t, 1, count, "checkpoint must not repeat the synthetic upstream operation")
	}
	var usage types.EvaluationBudgetUsage
	require.NoError(t, db.First(&usage, "run_id = ?", run.ID).Error)
	wantCalls := int64(4)
	if mode == "model-drift" {
		wantCalls = 3
	}
	require.EqualValues(t, wantCalls, usage.ReservedCalls)
	oldOwner, err := os.ReadFile(filepath.Join(dir, "old-owner"))
	require.NoError(t, err)
	changed, err := repo.TransitionRunStatus(ctx, 73, run.ID, types.EvaluationRunStatusUpdate{ExpectedLeaseOwner: string(oldOwner), Status: types.EvaluationRunStatusFailed})
	require.NoError(t, err)
	require.False(t, changed)
	_, err = repo.GetRun(ctx, 74, run.ID)
	require.Error(t, err)
	// Wait for the real KB deletion worker, not merely its released-at flag.
	require.Eventually(t, func() bool {
		for _, model := range []any{&types.KnowledgeBase{}, &types.Knowledge{}, &types.Chunk{}} {
			var count int64
			if db.Model(model).Where("tenant_id = ?", 73).Count(&count).Error != nil || count != 0 {
				return false
			}
		}
		files, _ := filepath.Glob(filepath.Join(dir, "corpus-*.txt"))
		return len(files) == 0
	}, 10*time.Second, 20*time.Millisecond)
}

type workerTestEnqueuer struct {
	client *asynq.Client
	queue  string
}

func (e workerTestEnqueuer) Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	return e.client.Enqueue(task, append(opts, asynq.Queue(e.queue))...)
}

type workerCrashRepository struct {
	interfaces.EvaluationRepository
	phase string
}

func (r *workerCrashRepository) ReserveEvaluationBudget(ctx context.Context, tenant uint64, run string, budget types.EvaluationBudget) error {
	return r.EvaluationRepository.(evaluationBudgetRepository).ReserveEvaluationBudget(ctx, tenant, run, budget)
}
func (r *workerCrashRepository) UpsertStage(ctx context.Context, tenant uint64, stage *types.EvaluationStage) error {
	if err := r.EvaluationRepository.UpsertStage(ctx, tenant, stage); err != nil {
		return err
	}
	if r.phase == "crash" && stage.StageName == types.EvaluationStageGeneration && stage.Status == types.EvaluationStageStatusSucceeded {
		item, err := r.GetCase(ctx, tenant, stage.RunID, stage.CaseID)
		if err == nil && item.CaseKey == "second" {
			os.Exit(23)
		}
	}
	return nil
}

type workerTestTenants struct{ interfaces.TenantService }

func (workerTestTenants) ListTenants(context.Context) ([]*types.Tenant, error) {
	return []*types.Tenant{{ID: 73}, {ID: 74}}, nil
}
func (workerTestTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id}, nil
}

type workerTestModels struct {
	kbCleanupModelService
	drift bool
}

func (m *workerTestModels) ListModels(context.Context) ([]*types.Model, error) {
	name := "synthetic-chat"
	if m.drift {
		name = "changed-synthetic-chat"
	}
	return []*types.Model{{ID: "embed", Name: "synthetic-embed", Type: types.ModelTypeEmbedding, Source: types.ModelSourceLocal}, {ID: "chat", Name: name, Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceLocal}}, nil
}
func workerSyntheticCall(ctx context.Context, id string, kind modelcall.CallType, output int64) error {
	if err := modelcall.Reserve(ctx, id, 32, output); err != nil {
		return err
	}
	modelcall.DefaultRecorder().Record(ctx, modelcall.Event{Descriptor: modelcall.Descriptor{ModelID: id, ModelName: "synthetic", Provider: "test-only", CallType: kind}, ProviderRequests: 1, StartedAt: time.Now(), Outcome: modelcall.OutcomeSuccess})
	return modelcall.EvidenceError(ctx)
}

type workerTestSession struct {
	interfaces.SessionService
	mode string
}

func (s *workerTestSession) KnowledgeQAByEvent(ctx context.Context, managed *types.ChatManage, _ []types.EventType) error {
	if s.mode == "retrieval" {
		return workerSyntheticCall(ctx, "embed", modelcall.CallTypeEmbedding, 0)
	}
	if err := workerSyntheticCall(ctx, "chat", modelcall.CallTypeChat, 32); err != nil {
		return err
	}
	managed.ChatResponse = &types.ChatResponse{Content: "synthetic"}
	return nil
}

type workerTestKnowledge struct {
	interfaces.KnowledgeService
	db  *gorm.DB
	dir string
}

func (k *workerTestKnowledge) CreateKnowledgeFromPassageSync(ctx context.Context, kbID string, _ []string, _ string) (*types.Knowledge, error) {
	if err := workerSyntheticCall(ctx, "embed", modelcall.CallTypeEmbedding, 0); err != nil {
		return nil, err
	}
	id := uuid.NewString()
	path := filepath.Join(k.dir, "corpus-"+id+".txt")
	if err := os.WriteFile(path, []byte("synthetic"), 0o600); err != nil {
		return nil, err
	}
	knowledge := &types.Knowledge{ID: id, TenantID: 73, KnowledgeBaseID: kbID, EmbeddingModelID: "embed", EnableStatus: "enabled", FilePath: path}
	if err := k.db.Create(knowledge).Error; err != nil {
		return nil, err
	}
	if err := k.db.Create(&types.Chunk{ID: uuid.NewString(), TenantID: 73, KnowledgeBaseID: kbID, KnowledgeID: id, Content: "synthetic"}).Error; err != nil {
		return nil, err
	}
	return knowledge, nil
}
func (*workerTestKnowledge) DeleteKnowledge(context.Context, string) error {
	return errors.New("injected direct-document cleanup failure: KB deletion worker must finish cleanup")
}

type workerTestFiles struct{ interfaces.FileService }

func (workerTestFiles) DeleteFile(_ context.Context, path string) error { return os.Remove(path) }
