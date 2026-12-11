package handler

import (
	"github.com/labstack/echo/v4"
)

func GetListeningQuestions(c echo.Context) error {
	return respondExamQuestionsBySkill(c, "listening")
}
