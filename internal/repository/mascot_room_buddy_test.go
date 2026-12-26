package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func buddyRows(t *testing.T, db *gorm.DB, code string) (people, buddies int64) {
	t.Helper()
	if err := realMembers(db).Model(&domain.MascotRoomMember{}).Where("room_code = ?", code).Count(&people).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&domain.MascotRoomMember{}).Where("room_code = ? AND kind = ?", code, domain.RoomMemberAI).Count(&buddies).Error; err != nil {
		t.Fatal(err)
	}
	return people, buddies
}

// buddyRoom is an active room holding `people` real members, owner first.
func buddyRoom(t *testing.T, db *gorm.DB, people int) (string, []*domain.User) {
	t.Helper()
	repo := NewMascotRoomRepository(db)
	users := []*domain.User{treeUser(t, db, "Chủ phòng")}
	view, err := repo.Create(context.Background(), users[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < people; i++ {
		u := treeUser(t, db, "Bạn")
		if _, err := repo.Join(context.Background(), u.ID, view.Code); err != nil {
			t.Fatal(err)
		}
		users = append(users, u)
	}
	return view.Code, users
}

func TestAIBuddyAddAndRemove(t *testing.T) {
	db := openTreeDB(t)
	repo := NewMascotRoomRepository(db)
	ctx := context.Background()
	code, users := buddyRoom(t, db, 2)
	owner, guest := users[0].ID, users[1].ID

	if _, err := repo.AddAIBuddy(ctx, uuid.New(), code, ""); !errors.Is(err, ErrMascotRoomNotMember) {
		t.Fatalf("stranger add %v", err)
	}
	if _, err := repo.RemoveAIBuddy(ctx, uuid.New(), code); !errors.Is(err, ErrMascotRoomNotMember) {
		t.Fatalf("stranger remove %v", err)
	}
	if _, err := repo.AddAIBuddy(ctx, owner, code, "be_nobody"); !errors.Is(err, ErrAIBuddyPersona) {
		t.Fatalf("persona %v", err)
	}
	if _, err := repo.AddAIBuddy(ctx, owner, "ZZZZZZ", ""); !errors.Is(err, ErrMascotRoomNotFound) {
		t.Fatalf("missing room %v", err)
	}
	view, err := repo.AddAIBuddy(ctx, guest, strings.ToLower(code), domain.AICompanionCam)
	if err != nil || view.MemberCount != 2 || view.Code != code {
		t.Fatalf("add %+v %v", view, err)
	}
	if persona, err := repo.AIBuddy(ctx, code); err != nil || persona != domain.AICompanionCam {
		t.Fatalf("lookup %q %v", persona, err)
	}
	if _, err := repo.AddAIBuddy(ctx, owner, code, domain.AICompanionMay); !errors.Is(err, ErrAIBuddyExists) {
		t.Fatalf("second buddy %v", err)
	}
	if people, buddies := buddyRows(t, db, code); people != 2 || buddies != 1 {
		t.Fatalf("rows %d %d", people, buddies)
	}
	for i := 0; i < 2; i++ {
		if _, err := repo.RemoveAIBuddy(ctx, owner, code); err != nil {
			t.Fatalf("remove %d: %v", i, err)
		}
	}
	if persona, err := repo.AIBuddy(ctx, code); err != nil || persona != "" {
		t.Fatalf("after remove %q %v", persona, err)
	}

	// The default persona is stable for one room.
	var first string
	for i := 0; i < 3; i++ {
		if _, err := repo.AddAIBuddy(ctx, owner, code, ""); err != nil {
			t.Fatal(err)
		}
		persona, err := repo.AIBuddy(ctx, code)
		if err != nil || persona == "" || (i > 0 && persona != first) {
			t.Fatalf("default %q then %q %v", first, persona, err)
		}
		first = persona
		if _, err := repo.RemoveAIBuddy(ctx, owner, code); err != nil {
			t.Fatal(err)
		}
	}

	if err := db.Model(&domain.MascotRoom{}).Where("code = ?", code).Update("ends_at", time.Now().UTC().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddAIBuddy(ctx, owner, code, ""); !errors.Is(err, ErrMascotRoomEnded) {
		t.Fatalf("ended %v", err)
	}
}

func TestAIBuddyStepsAsideForTheEighthPerson(t *testing.T) {
	db := openTreeDB(t)
	repo := NewMascotRoomRepository(db)
	ctx := context.Background()
	code, users := buddyRoom(t, db, 6)
	if _, err := repo.AddAIBuddy(ctx, users[0].ID, code, ""); err != nil {
		t.Fatal(err)
	}
	seventh := treeUser(t, db, "Bảy")
	view, err := repo.Join(ctx, seventh.ID, code)
	if err != nil || view.MemberCount != 7 {
		t.Fatalf("seventh %+v %v", view, err)
	}
	if people, buddies := buddyRows(t, db, code); people != 7 || buddies != 1 {
		t.Fatalf("seven %d %d", people, buddies)
	}
	// Rejoining is a no-op and leaves the buddy.
	if _, err := repo.Join(ctx, seventh.ID, code); err != nil {
		t.Fatal(err)
	}
	if _, buddies := buddyRows(t, db, code); buddies != 1 {
		t.Fatal("rejoin removed the buddy")
	}

	eighth := treeUser(t, db, "Tám")
	view, err = repo.Join(ctx, eighth.ID, code)
	if err != nil || view.MemberCount != 8 || !view.Joined {
		t.Fatalf("eighth %+v %v", view, err)
	}
	if people, buddies := buddyRows(t, db, code); people != 8 || buddies != 0 {
		t.Fatalf("eight %d %d", people, buddies)
	}
	if _, err := repo.AddAIBuddy(ctx, users[0].ID, code, ""); !errors.Is(err, ErrMascotRoomFull) {
		t.Fatalf("add to a full room %v", err)
	}
	if _, err := repo.Join(ctx, treeUser(t, db, "Chín").ID, code); !errors.Is(err, ErrMascotRoomFull) {
		t.Fatalf("ninth %v", err)
	}
}

func TestAIBuddyKeptWhenTheEighthJoinFails(t *testing.T) {
	db := openTreeDB(t)
	repo := NewMascotRoomRepository(db)
	ctx := context.Background()
	code, users := buddyRoom(t, db, 7)
	if _, err := repo.AddAIBuddy(ctx, users[0].ID, code, ""); err != nil {
		t.Fatal(err)
	}
	_, elsewhere := buddyRoom(t, db, 1)
	var taken *AlreadyInRoomError
	if _, err := repo.Join(ctx, elsewhere[0].ID, code); !errors.As(err, &taken) {
		t.Fatalf("join %v", err)
	}
	if people, buddies := buddyRows(t, db, code); people != 7 || buddies != 1 {
		t.Fatalf("rolled back %d %d", people, buddies)
	}
}

func TestAIBuddyIsInvisibleToSeatsCountsAndQuests(t *testing.T) {
	db := openQuestDB(t)
	repo := NewMascotRoomRepository(db)
	ctx := context.Background()
	code, users := buddyRoom(t, db, 2)
	owner := users[0].ID
	if _, err := repo.AddAIBuddy(ctx, owner, code, domain.AICompanionTra); err != nil {
		t.Fatal(err)
	}
	buddy, _ := domain.AICompanionByID(domain.AICompanionTra)

	view, err := repo.Get(ctx, owner, code)
	if err != nil || view.MemberCount != 2 {
		t.Fatalf("get %+v %v", view, err)
	}
	mine, err := repo.ListOpenForUser(ctx, owner)
	if err != nil || len(mine) != 1 || mine[0].MemberCount != 2 {
		t.Fatalf("mine %+v %v", mine, err)
	}
	mates, err := repo.ListLobbyMateIDs(ctx, owner)
	if err != nil || len(mates) != 1 || mates[0] != users[1].ID {
		t.Fatalf("mates %v %v", mates, err)
	}
	counts, err := activeMemberCounts(db, time.Now().UTC())
	if err != nil || len(counts) != 2 || counts[buddy.MemberID] != 0 {
		t.Fatalf("counts %v %v", counts, err)
	}
	if err := backfillSingleActiveSeats(db, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var seats int64
	if err := db.Model(&domain.MascotRoomActiveSeat{}).Where("user_id = ?", buddy.MemberID).Count(&seats).Error; err != nil || seats != 0 {
		t.Fatalf("buddy seats %d %v", seats, err)
	}
	// One buddy serves many rooms: its id never takes a one-room seat.
	otherCode, others := buddyRoom(t, db, 1)
	if _, err := repo.AddAIBuddy(ctx, others[0].ID, otherCode, domain.AICompanionTra); err != nil {
		t.Fatalf("same persona in another room %v", err)
	}
	shared, err := loadSharedRoom(db, owner, code, time.Now().UTC(), accessLive)
	if err != nil || len(shared.Members) != 2 {
		t.Fatalf("quest roster %+v %v", shared.Members, err)
	}
}

func TestAIBuddyDoesNotChangeTheTree(t *testing.T) {
	db := openTreeDB(t)
	repo := NewRoomTreeRepository(db)
	rooms := NewMascotRoomRepository(db)
	ctx := context.Background()
	owner := treeUser(t, db, "Lan")
	friend := treeUser(t, db, "Mai")
	code := treeRoom(t, db, owner, vnAt(2026, 11, 19, 10, 0))
	addTreeMember(t, db, code, friend.ID, vnAt(2026, 11, 19, 10, 0), domain.RoomMemberUser)
	// Added through the real path, with the persona id that has no users row.
	if err := db.Model(&domain.MascotRoom{}).Where("code = ?", code).Update("ends_at", time.Now().UTC().Add(30*24*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddAIBuddy(ctx, owner.ID, code, domain.AICompanionMay); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&domain.MascotRoomMember{}).Where("room_code = ? AND kind = ?", code, domain.RoomMemberAI).
		Update("joined_at", vnAt(2026, 11, 19, 11, 0)).Error; err != nil {
		t.Fatal(err)
	}
	may, _ := domain.AICompanionByID(domain.AICompanionMay)

	when := vnAt(2026, 11, 20, 10, 0)
	state, err := repo.State(ctx, owner.ID, code, when)
	if err != nil || state.Required != 2 || state.Waters != 0 {
		t.Fatalf("required %+v %v", state, err)
	}
	treeSkin(t, db, may.MemberID, when)
	if _, err := repo.Water(ctx, may.MemberID, code, "", when); !errors.Is(err, ErrTreeNotReal) {
		t.Fatalf("ai water %v", err)
	}
	treeSkin(t, db, owner.ID, when)
	state, err = repo.Water(ctx, owner.ID, code, "", when)
	if err != nil || state.Stage != 1 || state.Waters != 1 || state.Required != 2 {
		t.Fatalf("first water %+v %v", state, err)
	}
	treeSkin(t, db, friend.ID, when)
	state, err = repo.Water(ctx, friend.ID, code, "", when)
	if err != nil || state.Stage != 2 || state.Required != 2 {
		t.Fatalf("second water %+v %v", state, err)
	}

	for _, model := range []any{
		&domain.MascotRoomTreeWater{}, &domain.MascotRoomTreeReward{}, &domain.UserCoinLedger{},
		&domain.UserCoinWallet{}, &domain.MascotRoomActiveSeat{},
	} {
		var n int64
		if err := db.Model(model).Where("user_id = ?", may.MemberID).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("%T rows for the buddy: %d %v", model, n, err)
		}
	}

	// Dismissing it leaves no leave stint behind.
	if _, err := rooms.RemoveAIBuddy(ctx, owner.ID, code); err != nil {
		t.Fatal(err)
	}
	var leaves int64
	if err := db.Model(&domain.MascotRoomMemberLeave{}).Where("room_code = ?", code).Count(&leaves).Error; err != nil || leaves != 0 {
		t.Fatalf("leaves %d %v", leaves, err)
	}
}

func TestAIBuddyDoesNotKeepARoomAlive(t *testing.T) {
	db := openTreeDB(t)
	repo := NewMascotRoomRepository(db)
	ctx := context.Background()
	code, users := buddyRoom(t, db, 2)
	if _, err := repo.AddAIBuddy(ctx, users[0].ID, code, ""); err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if err := repo.Leave(ctx, u.ID, code); err != nil {
			t.Fatal(err)
		}
	}
	var rooms, members, leaves int64
	db.Model(&domain.MascotRoom{}).Where("code = ?", code).Count(&rooms)
	db.Model(&domain.MascotRoomMember{}).Where("room_code = ?", code).Count(&members)
	db.Model(&domain.MascotRoomMemberLeave{}).Where("room_code = ?", code).Count(&leaves)
	if rooms != 0 || members != 0 {
		t.Fatalf("room %d members %d leaves %d", rooms, members, leaves)
	}
}

func TestAccountDeletionDropsTheBuddyOfAnEmptiedRoom(t *testing.T) {
	db := openTreeDB(t)
	repo := NewMascotRoomRepository(db)
	ctx := context.Background()

	// The owner leaves first, so the guest is the only person when deleted.
	code, users := buddyRoom(t, db, 2)
	if _, err := repo.AddAIBuddy(ctx, users[1].ID, code, ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.Leave(ctx, users[0].ID, code); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return deleteOwnedMascotRooms(tx, users[1].ID) }); err != nil {
		t.Fatal(err)
	}
	if people, buddies := buddyRows(t, db, code); people != 0 || buddies != 0 {
		t.Fatalf("guest wipe %d %d", people, buddies)
	}

	// A room with another person keeps its buddy.
	code, users = buddyRoom(t, db, 2)
	if _, err := repo.AddAIBuddy(ctx, users[0].ID, code, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return deleteOwnedMascotRooms(tx, users[1].ID) }); err != nil {
		t.Fatal(err)
	}
	if people, buddies := buddyRows(t, db, code); people != 1 || buddies != 1 {
		t.Fatalf("shared room %d %d", people, buddies)
	}
}

func TestCompanionGiftOncePerVietnamDay(t *testing.T) {
	db := openTreeDB(t)
	repo := NewCompanionGiftRepository(db)
	ctx := context.Background()
	user := treeUser(t, db, "Lan").ID
	late := vnAt(2026, 11, 20, 23, 59)

	var wg sync.WaitGroup
	var mu sync.Mutex
	paid := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			granted, balance, day, err := repo.ClaimDaily(ctx, user, late)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || day != "2026-11-20" || balance != 5 {
				t.Errorf("claim %v %d %q %v", granted, balance, day, err)
			}
			if granted {
				paid++
			}
		}()
	}
	wg.Wait()
	if paid != 1 {
		t.Fatalf("paid %d times", paid)
	}
	// 17:01 UTC is already the next day in Vietnam.
	granted, balance, day, err := repo.ClaimDaily(ctx, user, time.Date(2026, 11, 20, 17, 1, 0, 0, time.UTC))
	if err != nil || !granted || balance != 10 || day != "2026-11-21" {
		t.Fatalf("next day %v %d %q %v", granted, balance, day, err)
	}
	var rows []domain.UserCoinLedger
	if err := db.Where("user_id = ?", user).Find(&rows).Error; err != nil || len(rows) != 2 {
		t.Fatalf("ledger %d %v", len(rows), err)
	}
	for _, row := range rows {
		if row.Amount != 5 || row.Reason != domain.CoinReasonAIBuddyGift || len(row.ID) > 80 {
			t.Fatalf("row %+v", row)
		}
	}
}

func TestMascotRoomAIBuddyMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/050_mascot_room_ai_buddy.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if string(up) != mascotRoomAIBuddySQL {
		t.Fatal("migrations/050 and the boot step differ")
	}
}

// Production may carry the users foreign key from migration 032, which would
// reject the persona id. SQLite does not enforce it.
func TestAIBuddy_PostgresDropsUsersForeignKey(t *testing.T) {
	db := openAccountDeletePostgres(t)
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`ALTER TABLE mascot_room_members ADD CONSTRAINT mascot_room_members_user_id_fkey
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE`).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewMascotRoomRepository(db)
	ctx := context.Background()
	code, users := buddyRoom(t, db, 7)
	if _, err := repo.AddAIBuddy(ctx, users[0].ID, code, domain.AICompanionMay); err == nil {
		t.Fatal("the foreign key should reject the buddy before the boot step")
	}
	for i := 0; i < 2; i++ {
		if err := AutoMigrate(db); err != nil {
			t.Fatalf("boot %d: %v", i, err)
		}
	}
	if _, err := repo.AddAIBuddy(ctx, users[0].ID, code, domain.AICompanionMay); err != nil {
		t.Fatal(err)
	}
	// Two joins race for the last seat. One wins and the buddy steps aside.
	joiners := []*domain.User{treeUser(t, db, "Tám"), treeUser(t, db, "Chín")}
	errs := make([]error, len(joiners))
	var wg sync.WaitGroup
	for i, u := range joiners {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = repo.Join(ctx, u.ID, code)
		}()
	}
	wg.Wait()
	full := 0
	for _, err := range errs {
		switch {
		case errors.Is(err, ErrMascotRoomFull):
			full++
		case err != nil:
			t.Fatal(err)
		}
	}
	if people, buddies := buddyRows(t, db, code); full != 1 || people != 8 || buddies != 0 {
		t.Fatalf("full %d people %d buddies %d", full, people, buddies)
	}
}
