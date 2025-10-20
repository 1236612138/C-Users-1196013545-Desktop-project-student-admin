//go:build enrollbench

package main

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"student-admin/backend"
)

func main() {
	// !!! 按你的实际密码改
	dsn := "root:1196013545@tcp(127.0.0.1:3306)/university?parseTime=true&charset=utf8mb4"

	store, err := backend.NewStore(dsn)
	if err != nil {
		log.Panicf("❌ 数据库连接失败: %v", err)
	}
	svc := backend.NewService(store)

	sectionID := int64(43001) // 改成你要压测的实际 section_id
	N := 50                   // 并发数

	fmt.Printf("🚀 开始并发选课测试 section_id=%d 并发=%d\n", sectionID, N)
	start := time.Now()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(N)

	results := make(chan string, N)
	for i := 0; i < N; i++ {
		studentID := int64(20001 + i) // 按需要换一个学生ID区间
		go func(sid int64) {
			defer wg.Done()
			// 超时保护
			done := make(chan struct{})
			var msg string
			go func() {
				res, err := svc.Enroll(sid, sectionID)
				if err != nil {
					msg = fmt.Sprintf("❌ 学生 %d: %v", sid, err)
				} else {
					msg = fmt.Sprintf("✅ 学生 %d: %s", sid, res)
				}
				close(done)
			}()
			select {
			case <-done:
				results <- msg
			case <-ctx.Done():
				results <- fmt.Sprintf("⏱️ 学生 %d: 超时", sid)
			}
		}(studentID)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	for m := range results {
		fmt.Println(m)
	}
	fmt.Printf("✅ 并发测试完成，总耗时：%.2f 秒\n", time.Since(start).Seconds())
}
