// Package logger provides a single zerolog-backed logger instance used
// throughout the application, including as the GORM and goose logger (see
// ezutil/v2/gorm.NewGormLogger and goose.SetLogger).
package logger

import (
	"errors"

	"github.com/itsLeonB/ezutil/v2"
	"github.com/itsLeonB/ezutil/v2/otel"
	"github.com/itsLeonB/ungerr"
)

var Global ezutil.Logger = noop{}

func Init(appNamespace string) {
	Global = otel.Init(appNamespace)
}

func Debug(args ...any) {
	Global.Debug(args...)
}

func Info(args ...any) {
	Global.Info(args...)
}

func Warn(args ...any) {
	Global.Warn(args...)
}

func Error(args ...any) {
	Global.Error(ezutil.MapSlice(args, func(arg any) any {
		if err, ok := arg.(error); ok {
			if app, ok := errors.AsType[ungerr.AppError](err); ok {
				return app.Details()
			}
		}
		return arg
	})...)
}

func Fatal(args ...any) {
	Global.Fatal(args...)
}

func Debugf(format string, args ...any) {
	Global.Debugf(format, args...)
}

func Infof(format string, args ...any) {
	Global.Infof(format, args...)
}

func Warnf(format string, args ...any) {
	Global.Warnf(format, args...)
}

func Errorf(format string, args ...any) {
	Global.Errorf(format, args...)
}

func Fatalf(format string, args ...any) {
	Global.Fatalf(format, args...)
}
