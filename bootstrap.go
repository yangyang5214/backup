package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// defaultConfigPaths 返回 ~/.backup 目录及默认 s3 / 清单路径。
func defaultConfigPaths() (dir, s3Path, filesPath string) {
	h := mustHome()
	dir = filepath.Join(h, ".backup")
	s3Path = filepath.Join(dir, "s3.yaml")
	filesPath = filepath.Join(dir, "files.txt")
	return dir, s3Path, filesPath
}

// bootstrapDefaultConfigs 确保 ~/.backup 存在；若当前使用的路径是默认路径且文件不存在，则写入内置示例。
func bootstrapDefaultConfigs(s3Path, filesPath string) error {
	dir, defS3, defFiles := defaultConfigPaths()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("创建配置目录 %s: %w", dir, err)
	}

	if s3Path == defS3 {
		if err := writeEmbeddedIfMissing("s3.example.yaml", s3Path, 0600); err != nil {
			return err
		}
	}
	if filesPath == defFiles {
		if err := writeEmbeddedIfMissing("files.example.txt", filesPath, 0644); err != nil {
			return err
		}
	}
	return nil
}

func writeEmbeddedIfMissing(embedName, dst string, perm fs.FileMode) error {
	_, err := os.Stat(dst)
	if err == nil {
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	b, err := embeddedExamples.ReadFile(embedName)
	if err != nil {
		return fmt.Errorf("读取内置示例 %s: %w", embedName, err)
	}
	if err := os.WriteFile(dst, b, perm); err != nil {
		return fmt.Errorf("写入 %s: %w", dst, err)
	}
	log.Printf("已自动生成示例配置: %s", dst)
	return nil
}
