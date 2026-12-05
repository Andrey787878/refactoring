// Package sync реализует фоновую синхронизацию данных из внешнего
// эмулятора деканата в локальную БД.
//
// Алгоритм одного прогона (Sync):
//  1. Читаем last_synced_at из sync_state.
//  2. Постранично читаем GET /api/v1/changes?since=<last_synced_at> пока has_more=false.
//  3. Для каждого изменения вызываем соответствующий upsert в БД.
//  4. Обновляем last_synced_at = now().
//
// При первом запуске (epoch) делаем полный импорт: дисциплины, затем
// аккаунты (студенты и преподаватели), затем долги из delta.
//
// Повторный запуск с теми же данными идемпотентен: ON CONFLICT DO UPDATE
// в upsert-запросах гарантирует, что дублей не возникнет.
package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/emulator"
	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/repo"
)

// pgUUIDForce конвертирует pgtype.UUID в pgtype.UUID с Valid=true —
// используется для system-пользователя (uuid.Nil), который реально есть в БД.
func pgUUIDForce(id pgtype.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id.Bytes, Valid: true}
}

const changesPageSize = 500

// Repository — хранилище, нужное циклу синхронизации.
type Repository interface {
	GetLastSyncedAt(context.Context) (time.Time, error)
	SetLastSyncedAt(context.Context, time.Time) error
	UpsertDisciplineFromSync(context.Context, repo.UpsertDisciplineParams) error
	UpsertDebtFromSync(context.Context, repo.UpsertDebtParams) error
	UpsertUserFromSync(context.Context, repo.UpsertUserParams) (pgtype.UUID, error)
	GetUserIDByExternalID(context.Context, string) (pgtype.UUID, error)
	GetDisciplineIDByExternalID(context.Context, string) (pgtype.UUID, error)
	AssignRoleFromSync(context.Context, pgtype.UUID, pgtype.UUID, string) error
	CountSyncedDisciplines(context.Context) (int64, error)
	CountSyncedUsers(context.Context) (int64, error)
	CountSyncedStudentsWithoutGroup(context.Context) (int64, error)
	CountSyncedDebts(context.Context) (int64, error)
}

// Service синхронизирует данные из эмулятора.
type Service struct {
	store        Repository
	client       *emulator.Client
	systemUserID pgtype.UUID // UUID пользователя-системы (created_by в upsert'ах)

	// groupNames — справочник group_id → name учебных групп. Перезагружается
	// в начале каждого Sync(). Доступа из нескольких горутин нет: Sync
	// вызывается шедулером по тику последовательно, изменения применяются
	// в одном цикле без горутин — поэтому мьютекс не нужен.
	groupNames map[string]string
}

// New сохраняет прежний конструктор и создаёт отдельное хранилище
// синхронизации поверх того же пула соединений.
func New(store *repo.Store, client *emulator.Client, systemUserID pgtype.UUID) *Service {
	if store == nil {
		return NewWithRepository(nil, client, systemUserID)
	}
	return NewWithRepository(repo.NewSyncStore(store.Pool()), client, systemUserID)
}

// NewWithRepository собирает сервис с узкой зависимостью от операций sync.
func NewWithRepository(store Repository, client *emulator.Client, systemUserID pgtype.UUID) *Service {
	return &Service{
		store:        store,
		client:       client,
		systemUserID: systemUserID,
		groupNames:   make(map[string]string),
	}
}

// Sync выполняет один цикл синхронизации: читает изменения из эмулятора
// и применяет их к локальной БД.
func (s *Service) Sync(ctx context.Context) error {
	since, err := s.store.GetLastSyncedAt(ctx)
	if err != nil {
		return fmt.Errorf("sync: get last_synced_at: %w", err)
	}

	s.prepareGroups(ctx)
	s.importInitialData(ctx, since)

	allChanges, err := s.getChanges(ctx, since)
	if err != nil {
		return err
	}
	if len(allChanges) == 0 {
		slog.Info("sync: нет новых изменений", "since", since)
		return s.store.SetLastSyncedAt(ctx, time.Now().UTC())
	}

	slog.Info("sync: получены изменения", "count", len(allChanges), "since", since)
	errs, rateLimitedHits := s.applyChanges(ctx, allChanges)

	// Если был rate limit — не двигаем last_synced_at, повторим при следующем тике.
	if rateLimitedHits > 0 {
		slog.Warn("sync: rate limited, last_synced_at не сдвигается",
			"hits", rateLimitedHits)
		return fmt.Errorf("sync: rate limited (%d запросов 429), повтор на следующем тике", rateLimitedHits)
	}

	if err := s.store.SetLastSyncedAt(ctx, time.Now().UTC()); err != nil {
		return fmt.Errorf("sync: set last_synced_at: %w", err)
	}

	if len(errs) > 0 {
		return fmt.Errorf("sync: %d ошибок: %s", len(errs), strings.Join(errs, "; "))
	}
	return nil
}

// prepareGroups refreshes the group lookup and performs the one-time student back-fill.
func (s *Service) prepareGroups(ctx context.Context) {
	// Загружаем справочник групп заранее, чтобы при upsert'е аккаунтов
	// резолвить group_id → group_name без HTTP-запроса на каждого студента.
	// Best-effort: при ошибке group_name просто не заполнится в этом
	// прогоне (COALESCE в upsert сохранит прежнее значение).
	s.loadGroups(ctx)

	// Разовый back-fill групп: студенты, засинхроненные ДО feat/sync-student-groups,
	// имеют group_name = NULL и не переобновятся через /changes, пока не изменятся
	// в эмуляторе (эмулятор кладёт в /changes только реально изменившиеся аккаунты).
	// Если справочник групп непуст и такие студенты есть — переимпортируем
	// студенческие аккаунты: upsertAccount проставит group_name, COALESCE в
	// UpsertUserFromSync остального не тронет. Условие самозатухающее — как только
	// NULL-студентов не останется, back-fill больше не запускается.
	if len(s.groupNames) > 0 {
		if n, _ := s.store.CountSyncedStudentsWithoutGroup(ctx); n > 0 {
			slog.Info("sync: back-fill групп студентов", "without_group", n)
			if err := s.importAllAccounts(ctx, "student"); err != nil {
				slog.Warn("sync: ошибка back-fill групп студентов", "err", err)
			}
		}
	}
}

// importInitialData imports reference data on the first sync only.
func (s *Service) importInitialData(ctx context.Context, since time.Time) {
	// При первом запуске делаем полный импорт справочников.
	// Каждый этап проверяет наличие данных в БД — если они уже есть,
	// пропускаем чтобы не тратить rate-limit эмулятора впустую.
	if since.Year() == 1970 {
		slog.Info("sync: первый запуск, полный импорт")
		if n, _ := s.store.CountSyncedDisciplines(ctx); n == 0 {
			if err := s.importAllDisciplines(ctx); err != nil {
				slog.Warn("sync: ошибка импорта дисциплин", "err", err)
			}
		} else {
			slog.Info("sync: дисциплины уже загружены, пропускаем", "count", n)
		}
		if n, _ := s.store.CountSyncedUsers(ctx); n == 0 {
			if err := s.importAllAccounts(ctx, "student"); err != nil {
				slog.Warn("sync: ошибка импорта студентов", "err", err)
			}
			if err := s.importAllAccounts(ctx, "teacher"); err != nil {
				slog.Warn("sync: ошибка импорта преподавателей", "err", err)
			}
		} else {
			slog.Info("sync: пользователи уже загружены, пропускаем", "synced_users", n)
		}
		if n, _ := s.store.CountSyncedDebts(ctx); n == 0 {
			if err := s.importAllDebts(ctx); err != nil {
				slog.Warn("sync: ошибка импорта долгов", "err", err)
			}
		} else {
			slog.Info("sync: долги уже загружены, пропускаем", "count", n)
		}
	}
}

// getChanges reads all pages after since, following the emulator's cursor.
func (s *Service) getChanges(ctx context.Context, since time.Time) ([]emulator.ChangeEntry, error) {
	var allChanges []emulator.ChangeEntry
	currentSince := since
	for {
		page, err := s.client.GetChangesPage(ctx, currentSince, changesPageSize)
		if err != nil {
			if errors.Is(err, emulator.ErrRateLimited) {
				return nil, fmt.Errorf("sync: get changes rate limited, повтор на следующем тике")
			}
			return nil, fmt.Errorf("sync: get changes: %w", err)
		}
		allChanges = append(allChanges, page.Entries...)
		if !page.HasMore {
			break
		}
		// next_since — строка RFC3339 от эмулятора; парсим как курсор следующей страницы.
		nextT, parseErr := time.Parse(time.RFC3339, page.NextSince)
		if parseErr != nil || nextT.Equal(currentSince) {
			// Не смогли разобрать курсор — выходим чтобы не зациклиться.
			break
		}
		currentSince = nextT
	}
	return allChanges, nil
}

// applyChanges applies each change in order and collects failures and rate limits.
func (s *Service) applyChanges(ctx context.Context, allChanges []emulator.ChangeEntry) ([]string, int) {
	var errs []string
	rateLimitedHits := 0
	for _, ch := range allChanges {
		if err := s.applyChange(ctx, ch); err != nil {
			slog.Warn("sync: ошибка применения изменения",
				"entity_type", ch.EntityType,
				"entity_id", ch.EntityID,
				"err", err,
			)
			errs = append(errs, fmt.Sprintf("%s/%s: %v", ch.EntityType, ch.EntityID, err))
			if errors.Is(err, emulator.ErrRateLimited) {
				rateLimitedHits++
			}
		}
	}
	return errs, rateLimitedHits
}

// LastSyncedAt возвращает время последней успешной синхронизации.
func (s *Service) LastSyncedAt(ctx context.Context) (time.Time, error) {
	return s.store.GetLastSyncedAt(ctx)
}

// applyChange обрабатывает одно изменение из эмулятора.
//
// Эмулятор кладёт ПОЛНЫЙ объект изменённой сущности в ch.NewValue —
// именно её и используем. Это даёт два больших плюса:
//
//  1. Никаких дополнительных HTTP-запросов на каждое изменение. Раньше
//     для 1000 changes мы делали 1000 GET'ов (по одному на каждый
//     entity_id) — эмулятор отрубал нас по rate-limit на 50-м запросе,
//     sync вис на минуты с context-deadline.
//  2. Не нужны несуществующие endpoint'ы вроде /api/v1/accounts/:id —
//     раньше код их зовёт, эмулятор возвращает 404, sync падает.
//
// Если ch.NewValue пустой (action="deleted" / "purged") — пропускаем.
// Soft-delete в нашей БД мы пока не зеркалим эмуляторный, потому что
// в текущем ТЗ удалений нет.
func (s *Service) applyChange(ctx context.Context, ch emulator.ChangeEntry) error {
	if len(ch.NewValue) == 0 {
		return nil
	}
	switch ch.EntityType {
	case "discipline":
		return s.applyDisciplineChange(ctx, ch.NewValue)
	case "account":
		return s.applyAccountChange(ctx, ch.NewValue)
	case "debt":
		return s.applyDebtChange(ctx, ch.NewValue)
	default:
		// "group" и любые будущие сущности — отдельной таблицы групп нет
		// (BACK-01: group_name хранится строкой в users.group_name). Сам
		// change-объект группы пропускаем: название группы студента берётся
		// из account.group_id и резолвится через справочник ListGroups
		// (см. resolveGroupName в upsertAccount), который перезагружается
		// в начале каждого Sync — поэтому переименование группы подхватится.
		return nil
	}
}

// decodeChangeValue парсит map[string]any в типизированный DTO через
// JSON round-trip. Не самый быстрый способ, но без зависимостей и
// без необходимости вручную мапить поля. На наших объёмах (десятки
// тысяч changes за полный импорт) это всё равно быстрее одного
// HTTP-запроса к эмулятору.
func decodeChangeValue[T any](raw map[string]any) (T, error) {
	var dto T
	b, err := json.Marshal(raw)
	if err != nil {
		return dto, fmt.Errorf("marshal change value: %w", err)
	}
	if err := json.Unmarshal(b, &dto); err != nil {
		return dto, fmt.Errorf("unmarshal change value: %w", err)
	}
	return dto, nil
}

func (s *Service) applyDisciplineChange(ctx context.Context, raw map[string]any) error {
	d, err := decodeChangeValue[emulator.DisciplineDTO](raw)
	if err != nil {
		return err
	}
	code := d.Code
	if code == "" {
		code = "EXT-" + d.ID
	}
	return s.store.UpsertDisciplineFromSync(ctx, repo.UpsertDisciplineParams{
		Name:         d.Name,
		Code:         code,
		Description:  d.Description,
		ExternalID:   d.ID,
		SystemUserID: s.systemUserID,
	})
}

func (s *Service) applyAccountChange(ctx context.Context, raw map[string]any) error {
	a, err := decodeChangeValue[emulator.AccountDTO](raw)
	if err != nil {
		return err
	}
	return s.upsertAccount(ctx, a)
}

func (s *Service) applyDebtChange(ctx context.Context, raw map[string]any) error {
	d, err := decodeChangeValue[emulator.DebtDTO](raw)
	if err != nil {
		return err
	}
	return s.applyDebt(ctx, d, d.ID)
}

// ── Дисциплины ────────────────────────────────────────────────────────────────

func (s *Service) importAllDisciplines(ctx context.Context) error {
	const pageSize = 100
	page := 1
	total := 0
	for {
		items, meta, err := s.client.ListDisciplines(ctx, emulator.PageRequest{Page: page, Limit: pageSize})
		if err != nil {
			return fmt.Errorf("page %d: %w", page, err)
		}
		for _, d := range items {
			code := d.Code
			if code == "" {
				code = "EXT-" + d.ID
			}
			if err := s.store.UpsertDisciplineFromSync(ctx, repo.UpsertDisciplineParams{
				Name:         d.Name,
				Code:         code,
				Description:  d.Description,
				ExternalID:   d.ID,
				SystemUserID: s.systemUserID,
			}); err != nil {
				slog.Warn("sync: upsert discipline failed", "id", d.ID, "err", err)
			}
		}
		total += len(items)
		if page >= meta.TotalPages {
			break
		}
		page++
	}
	slog.Info("sync: дисциплины импортированы", "count", total)
	return nil
}

// syncDiscipline / syncAccount / syncDebt раньше использовались в applyChange
// для индивидуального fetch'а сущности через GET /api/v1/{type}/{id}.
// Удалены: эмулятор присылает полный объект в change.NewValue, дополнительные
// HTTP-запросы избыточны и упирались в rate-limit. См. applyDisciplineChange /
// applyAccountChange / applyDebtChange — они работают с map[string]any напрямую.
//
// GetAccount остаётся в emulator/client.go как back-compat (вдруг кто-то
// захочет fetch по id), но при синхронизации через /changes он больше
// не зовётся.

// ── Группы ────────────────────────────────────────────────────────────────────

// loadGroups перезагружает справочник group_id → name из эмулятора.
// Групп единицы, поэтому тянем все разом в начале Sync, чтобы не делать
// HTTP-запрос на каждого студента. Best-effort: при ошибке оставляем
// прежний справочник (на первом прогоне — пустой), group_name тогда
// просто не заполнится.
func (s *Service) loadGroups(ctx context.Context) {
	const pageSize = 100
	names := make(map[string]string)
	page := 1
	for {
		items, meta, err := s.client.ListGroups(ctx, emulator.PageRequest{Page: page, Limit: pageSize})
		if err != nil {
			slog.Warn("sync: не удалось загрузить справочник групп, group_name может не заполниться", "err", err)
			return
		}
		for _, g := range items {
			if g.ID != "" && g.Name != "" {
				names[g.ID] = g.Name
			}
		}
		if page >= meta.TotalPages {
			break
		}
		page++
	}
	s.groupNames = names
	slog.Info("sync: справочник групп загружен", "count", len(names))
}

// resolveGroupName возвращает название группы по её ID для записи в
// users.group_name. Сначала смотрит в предзагруженный справочник; если
// группы там нет (создана в середине прогона) — лениво запрашивает
// GetGroup и кэширует. Возвращает nil, если group_id пуст или группу не
// удалось разрешить — тогда upsert не трогает существующий group_name.
func (s *Service) resolveGroupName(ctx context.Context, groupID string) *string {
	if groupID == "" {
		return nil
	}
	if name, ok := s.groupNames[groupID]; ok {
		if name == "" {
			return nil
		}
		return &name
	}
	g, err := s.client.GetGroup(ctx, groupID)
	if err != nil {
		slog.Warn("sync: не удалось разрешить группу", "group_id", groupID, "err", err)
		return nil
	}
	s.groupNames[groupID] = g.Name
	if g.Name == "" {
		return nil
	}
	return &g.Name
}

// ── Аккаунты (студенты / преподаватели) ──────────────────────────────────────

// importAllAccounts постранично импортирует аккаунты нужной роли.
// role: "student" | "teacher"
func (s *Service) importAllAccounts(ctx context.Context, role string) error {
	const pageSize = 100
	page := 1
	total := 0
	for {
		items, meta, err := s.client.ListAccounts(ctx, role, emulator.PageRequest{Page: page, Limit: pageSize})
		if err != nil {
			return fmt.Errorf("page %d: %w", page, err)
		}
		for _, a := range items {
			if err := s.upsertAccount(ctx, a); err != nil {
				slog.Warn("sync: upsert account failed", "id", a.ID, "role", a.Role, "err", err)
			}
		}
		total += len(items)
		if page >= meta.TotalPages {
			break
		}
		page++
	}
	slog.Info("sync: аккаунты импортированы", "role", role, "count", total)
	return nil
}

// upsertAccount вставляет/обновляет пользователя и назначает ему роль.
func (s *Service) upsertAccount(ctx context.Context, a emulator.AccountDTO) error {
	// Пропускаем неактивных пользователей.
	if a.Status == "inactive" || a.Status == "blocked" {
		return nil
	}
	// Пропускаем роли, которые не относятся к student/teacher.
	roleSlug := normalizeRole(a.Role)
	if roleSlug == "" {
		return nil
	}

	// linked_entity_id — это ID студента/преподавателя, который используется
	// в долгах (debt.student_id). Храним его как external_id пользователя,
	// чтобы syncDebt мог найти пользователя по debt.student_id.
	extID := a.LinkedEntityID
	if extID == "" {
		extID = a.ID // fallback на ID аккаунта если linked_entity_id не заполнен
	}

	// Группа есть только у студентов. Резолвим group_id → name; у
	// преподавателей group_id пуст → groupName == nil (group_name не трогаем).
	var groupName *string
	if roleSlug == "student" {
		groupName = s.resolveGroupName(ctx, a.GroupID)
	}

	userID, err := s.store.UpsertUserFromSync(ctx, repo.UpsertUserParams{
		Email:        a.Email,
		FirstName:    a.FirstName,
		LastName:     a.LastName,
		MiddleName:   a.MiddleName,
		ExternalID:   extID,
		PasswordHash: a.PasswordHash,
		GroupName:    groupName,
	})
	if err != nil {
		return fmt.Errorf("upsert user %s: %w", a.ID, err)
	}

	if err := s.store.AssignRoleFromSync(ctx, userID, s.systemUserID, roleSlug); err != nil {
		return fmt.Errorf("assign role %s to %s: %w", roleSlug, a.ID, err)
	}
	return nil
}

// normalizeRole приводит роль из эмулятора к slug нашей системы.
func normalizeRole(emulatorRole string) string {
	switch strings.ToLower(emulatorRole) {
	case "student":
		return "student"
	case "teacher":
		return "teacher"
	default:
		return ""
	}
}

// ── Долги ─────────────────────────────────────────────────────────────────────

// applyDebt выполняет upsert долга из DTO в БД.
// Вынесено отдельно чтобы importAllDebts мог использовать данные из списка
// напрямую, без повторного запроса к /api/v1/debts/{id}.
func (s *Service) applyDebt(ctx context.Context, d emulator.DebtDTO, externalID string) error {
	// Ищем дисциплину по external_id.
	disciplineID, err := s.store.GetDisciplineIDByExternalID(ctx, d.DisciplineID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("дисциплина %s ещё не синхронизирована", d.DisciplineID)
		}
		return fmt.Errorf("get discipline: %w", err)
	}

	// Ищем студента по external_id (= linked_entity_id аккаунта).
	studentID, err := s.store.GetUserIDByExternalID(ctx, d.StudentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("студент %s ещё не синхронизирован", d.StudentID)
		}
		return fmt.Errorf("get student: %w", err)
	}

	// Преподаватель опционален — используем системного пользователя как fallback.
	issuedBy := s.systemUserID
	if d.TeacherID != "" {
		if teacherID, err := s.store.GetUserIDByExternalID(ctx, d.TeacherID); err == nil {
			issuedBy = teacherID
		}
	}

	status := d.Status
	if status == "" {
		status = "open"
	}

	var finalGrade *int32
	var gradedAt pgtype.Timestamptz
	var gradedBy pgtype.UUID

	if d.Grade != nil && status == "graded" {
		gradeVal := *d.Grade
		if gradeVal < 2 || gradeVal > 5 {
			gradeVal = 2
		}
		g := int32(gradeVal) //nolint:gosec
		finalGrade = &g
		gradedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
		gradedBy = pgUUIDForce(issuedBy)
	}

	return s.store.UpsertDebtFromSync(ctx, repo.UpsertDebtParams{
		StudentID:    studentID,
		DisciplineID: disciplineID,
		IssuedBy:     pgUUIDForce(issuedBy),
		ExternalID:   externalID,
		Notes:        d.Notes,
		Status:       status,
		FinalGrade:   finalGrade,
		GradedAt:     gradedAt,
		GradedBy:     gradedBy,
	})
}

// importAllDebts постранично импортирует все долги из эмулятора напрямую
// из списка, без повторных запросов по отдельным ID.
func (s *Service) importAllDebts(ctx context.Context) error {
	const pageSize = 100
	page := 1
	total := 0
	errCount := 0
	for {
		items, meta, err := s.client.ListDebts(ctx, emulator.PageRequest{Page: page, Limit: pageSize})
		if err != nil {
			return fmt.Errorf("page %d: %w", page, err)
		}
		for _, d := range items {
			if err := s.applyDebt(ctx, d, d.ID); err != nil {
				slog.Warn("sync: upsert debt failed", "id", d.ID, "err", err)
				errCount++
			}
		}
		total += len(items)
		if page >= meta.TotalPages {
			break
		}
		page++
	}
	slog.Info("sync: долги импортированы", "total", total, "errors", errCount)
	return nil
}
