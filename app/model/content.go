package model

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type Lesson struct {
	Slug  string `bson:"slug" json:"slug" validate:"required,max=100,nospace"`
	Title string `bson:"title" json:"title" validate:"required"`
	Body  string `bson:"body" json:"body" validate:"required"`
}

type Chapter struct {
	Title   string   `bson:"title" json:"title" validate:"required"`
	Lessons []Lesson `bson:"lessons" json:"lessons" validate:"dive"`
}

type Question struct {
	ID      string   `bson:"id" json:"id"`
	Text    string   `bson:"text" json:"text"`
	Options []string `bson:"options" json:"options"`
	Answer  int      `bson:"answer" json:"-"`
}

type Quiz struct {
	Slug      string     `bson:"slug" json:"slug"`
	Title     string     `bson:"title" json:"title"`
	Questions []Question `bson:"questions" json:"questions"`
}

type ModuleContent struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	ModuleID  int           `bson:"module_id" json:"module_id"`
	Title     string        `bson:"title" json:"title"`
	Chapters  []Chapter     `bson:"chapters" json:"chapters"`
	Quizzes   []Quiz        `bson:"quizzes" json:"quizzes"`
	CreatedAt time.Time     `bson:"created_at" json:"created_at"`
	UpdatedAt time.Time     `bson:"updated_at" json:"updated_at"`
}