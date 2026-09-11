package middleware

import (
	"context"
	"errors"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/internal/apperror"
)

// ErrorHandler intercepts errors appended to c.Errors and maps them to standardized AppError responses.
func ErrorHandler() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Next(ctx)

		if len(c.Errors) > 0 {
			err := c.Errors.Last().Err
			var appErr *apperror.AppError
			if errors.As(err, &appErr) {
				c.JSON(appErr.HTTPStatus, appErr)
				return
			}

			c.JSON(consts.StatusInternalServerError, apperror.New(
				apperror.ErrInternalServer,
				"An unexpected internal server error occurred",
				consts.StatusInternalServerError,
			))
		}
	}
}
