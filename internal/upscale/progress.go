package upscale

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

func validateGPUIds(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "-1" || strings.EqualFold(value, "auto") || value == "自动" {
		return "", nil
	}
	parts := strings.Split(value, ",")
	if len(parts) > 16 {
		return "", newError(CodeBadRequest, "最多指定 16 个 GPU")
	}
	seen := map[int]bool{}
	for index, part := range parts {
		device, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || device < 0 || device > 31 || seen[device] {
			return "", newError(CodeBadRequest, "GPU ID 必须为不重复的 0–31，可用逗号分隔")
		}
		seen[device] = true
		parts[index] = strconv.Itoa(device)
	}
	return strings.Join(parts, ","), nil
}

type inferenceLog struct {
	pending []byte
	tail    []byte
	notify  func(int, string)
}

func (log *inferenceLog) Write(data []byte) (int, error) {
	log.tail = append(log.tail, data...)
	if len(log.tail) > 16<<10 {
		keep := 16 << 10
		copy(log.tail, log.tail[len(log.tail)-keep:])
		log.tail = log.tail[:keep]
	}
	for _, b := range data {
		if b == '\r' {
			log.pending = append(log.pending, '\n')
		} else {
			log.pending = append(log.pending, b)
		}
	}
	for {
		end := bytes.IndexByte(log.pending, '\n')
		if end < 0 {
			break
		}
		line := strings.TrimSpace(string(log.pending[:end]))
		remaining := len(log.pending) - (end + 1)
		copy(log.pending, log.pending[end+1:])
		log.pending = log.pending[:remaining]
		if line == "" || log.notify == nil {
			continue
		}
		percent := -1
		if strings.HasSuffix(line, "%") {
			var value float64
			if _, err := fmt.Sscanf(line, "%f%%", &value); err == nil && value >= 0 && value <= 100 {
				percent = int(value)
			}
		}
		log.notify(percent, line)
	}
	if len(log.pending) > 4096 {
		keep := 4096
		copy(log.pending, log.pending[len(log.pending)-keep:])
		log.pending = log.pending[:keep]
	}
	return len(data), nil
}

func (log *inferenceLog) String() string { return string(log.tail) }
