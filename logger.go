package qdrantmgr

// Logger 定义库内最小日志接口，由调用方自行适配具体日志实现。
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}

type nopLogger struct{}

func (nopLogger) Info(string, ...any)  {}
func (nopLogger) Warn(string, ...any)  {}
func (nopLogger) Error(string, ...any) {}

func ensureLogger(logger Logger) Logger {
	if logger == nil {
		return nopLogger{}
	}
	return logger
}
