package main

import (
	"bufio"
	"os"
	"strings"
)

// loadDotEnv nạp file .env (giống `import 'dotenv/config'` bên Node):
// KEY=VALUE, bỏ qua dòng trống và dòng bắt đầu bằng #, hỗ trợ "export ",
// giá trị trong '...', "..." (có \n) hoặc `...`, comment " #" sau giá trị không có nháy.
// Biến đã có sẵn trong môi trường thì KHÔNG bị ghi đè. Không có file thì bỏ qua.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		key, value, ok := parseDotEnvLine(sc.Text())
		if !ok {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return sc.Err()
}

func parseDotEnvLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimPrefix(line, "export ")

	eq := strings.IndexByte(line, '=')
	if eq <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(line[:eq])
	if key == "" || strings.ContainsAny(key, " \t") {
		return "", "", false
	}
	value = strings.TrimSpace(line[eq+1:])

	if len(value) >= 2 {
		q := value[0]
		if q == '"' || q == '\'' || q == '`' {
			if end := strings.IndexByte(value[1:], q); end >= 0 {
				value = value[1 : end+1]
				if q == '"' {
					value = strings.ReplaceAll(value, "\\n", "\n")
					value = strings.ReplaceAll(value, "\\r", "\r")
				}
				return key, value, true
			}
		}
	}
	if i := strings.Index(value, " #"); i >= 0 {
		value = strings.TrimSpace(value[:i])
	}
	return key, value, true
}
