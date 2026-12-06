//go:build integration

package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
)

// openTestMongo membuka koneksi ke MongoDB untuk test integrasi.
// Sesuaikan URI/database dengan setup integration test yang sudah ada
// (mis. helper bersama di tests/integration/helpers_test.go).
func openTestMongo(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("MONGO_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	dbName := os.Getenv("MONGO_DB")
	if dbName == "" {
		dbName = "bansos_test"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("gagal koneksi mongo: %v", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatalf("mongo tidak merespon: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Disconnect(context.Background())
	})
	return client.Database(dbName)
}

func TestContentRepository_UpsertAndGet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db := openTestMongo(t)
	repo := repository.NewContentRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes gagal: %v", err)
	}

	moduleID := 99001
	_, _ = db.Collection(repository.CollectionModuleContents).
		DeleteMany(ctx, map[string]any{"module_id": moduleID})
	t.Cleanup(func() {
		_, _ = db.Collection(repository.CollectionModuleContents).
			DeleteMany(context.Background(), map[string]any{"module_id": moduleID})
	})

	// 1. Insert awal via Upsert — jalur ini yang dulu crash karena
	//    "cannot decode objectID into a string type".
	first, err := repo.Upsert(ctx, model.ModuleContent{
		ModuleID: moduleID,
		Title:    "Modul Awal",
		Chapters: []model.Chapter{
			{Title: "Bab 1", Lessons: []model.Lesson{{Slug: "l1", Title: "Intro", Body: "Isi"}}},
		},
		Quizzes: []model.Quiz{
			{
				Slug:  "kuis-1",
				Title: "Kuis 1",
				Questions: []model.Question{
					{ID: "q1", Text: "1+1?", Options: []string{"1", "2"}, Answer: 1},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Upsert insert gagal: %v", err)
	}
	if first.ID.IsZero() {
		t.Fatalf("ID dokumen hasil upsert tidak boleh kosong")
	}

	// 2. Update pada module_id yang sama — created_at harus tetap.
	second, err := repo.Upsert(ctx, model.ModuleContent{
		ModuleID: moduleID,
		Title:    "Modul Revisi",
		Chapters: first.Chapters,
		Quizzes:  first.Quizzes,
	})
	if err != nil {
		t.Fatalf("Upsert update gagal: %v", err)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("created_at berubah saat update: awal=%v, baru=%v",
			first.CreatedAt, second.CreatedAt)
	}
	if second.ID != first.ID {
		t.Fatalf("_id berubah saat update: %v → %v", first.ID, second.ID)
	}

	// 3. Verifikasi GetByModuleID & field Answer tersimpan (tag bson:"answer").
	got, err := repo.GetByModuleID(ctx, moduleID)
	if err != nil {
		t.Fatalf("GetByModuleID gagal: %v", err)
	}
	if got.Title != "Modul Revisi" ||
		len(got.Quizzes) != 1 ||
		got.Quizzes[0].Questions[0].Answer != 1 {
		t.Fatalf("data tersimpan tidak sesuai: %+v", got)
	}
}