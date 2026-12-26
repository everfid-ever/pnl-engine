// Package kafka 将实时输入转交既有导入服务，并负责隔离与位点确认。
package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/pnl_api"
	"github.com/everfid-ever/pnl-engine/biz/application/service"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

const (
	inputTopic  = "pnl.ingest.v1"
	failedTopic = "pnl.ingest.v1.failed"
	group       = "pnl-engine-ingest-v1"
)

// Run 每次只处理一个位点，避免跨过尚未落库或隔离失败的记录。
func Run(ctx context.Context, brokers []string, ingest service.IIngestService, logger *slog.Logger) error {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		// 进程异常退出后，尽快释放分区供同组实例接管。
		kgo.SessionTimeout(12*time.Second),
		kgo.ConsumeTopics(inputTopic),
		kgo.ConsumeStartOffset(kgo.NewOffset().AtStart()),
		kgo.ConsumeResetOffset(kgo.NoResetOffset()),
		kgo.FetchIsolationLevel(kgo.ReadCommitted()),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerBatchMaxBytes(4<<20),
		kgo.RecordDeliveryTimeout(20*time.Second),
	)
	if err != nil {
		return fmt.Errorf("invalid Kafka client configuration")
	}
	defer client.CloseAllowingRebalance()

	for ctx.Err() == nil {
		fetches := client.PollRecords(ctx, 1)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if failures := fetches.Errors(); len(failures) > 0 {
			return fmt.Errorf("Kafka fetch failed at partition %d: %w", failures[0].Partition, failures[0].Err)
		}
		for record := range fetches.RecordsAll() {
			// 处理、隔离和确认期间保留分区所有权，任何失败都停止本次消费。
			err = process(ctx, client, ingest, logger, record)
			client.AllowRebalance()
			if err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func process(ctx context.Context, client *kgo.Client, ingest service.IIngestService, logger *slog.Logger, record *kgo.Record) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	msg, err := parse(record)
	log := logger.With("topic", record.Topic, "partition", record.Partition, "offset", record.Offset,
		"source", msg.source, "message_id", msg.id, "kind", msg.kind)
	if err == nil {
		err = apply(ctx, ingest, msg, record.Value)
	}
	if err != nil {
		var failure *errorx.Error
		if !errors.As(err, &failure) {
			return fmt.Errorf("Kafka import interrupted at partition %d offset %d: %w", record.Partition, record.Offset, err)
		}
		switch failure.Code {
		case errno.CodeInvalidRequest, errno.CodePayloadTooLarge, errno.CodeBatchLimitExceeded,
			errno.CodeNotFound, errno.CodeInputConflict, errno.CodeRevisionConflict,
			errno.CodeValidationFailed, errno.CodeLimitExceeded:
			// 隔离消息保留原始输入，诊断头使用原位点定位重复隔离。
			headers := append([]kgo.RecordHeader(nil), record.Headers...)
			headers = append(headers,
				kgo.RecordHeader{Key: "pnl-failure-topic", Value: []byte(record.Topic)},
				kgo.RecordHeader{Key: "pnl-failure-partition", Value: []byte(strconv.FormatInt(int64(record.Partition), 10))},
				kgo.RecordHeader{Key: "pnl-failure-offset", Value: []byte(strconv.FormatInt(record.Offset, 10))},
				kgo.RecordHeader{Key: "pnl-failure-code", Value: []byte(failure.Code)},
				kgo.RecordHeader{Key: "pnl-failure-reason", Value: []byte(failure.Reason)},
				kgo.RecordHeader{Key: "pnl-failure-field", Value: []byte(failure.Field)},
			)
			failed := &kgo.Record{Topic: failedTopic, Key: record.Key, Value: record.Value, Headers: headers}
			if err := client.ProduceSync(ctx, failed).FirstErr(); err != nil {
				return fmt.Errorf("Kafka isolation failed at partition %d offset %d: %w", record.Partition, record.Offset, err)
			}
			log.Warn("Kafka input isolated", "code", failure.Code, "reason", failure.Reason, "field", failure.Field)
		default:
			return fmt.Errorf("Kafka import failed at partition %d offset %d: %w", record.Partition, record.Offset, failure)
		}
	}
	// 正常路径在 MySQL 提交后确认，错误路径在隔离主题确认后推进。
	if err := client.CommitRecords(ctx, record); err != nil {
		return fmt.Errorf("Kafka offset commit failed at partition %d offset %d: %w", record.Partition, record.Offset, err)
	}
	log.Info("Kafka offset committed")
	return nil
}

func apply(ctx context.Context, ingest service.IIngestService, msg message, body []byte) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch msg.kind {
		case "events":
			_, err = ingest.ImportEvents(ctx, &api.ImportEventsReq{RawBody: body})
		case "prices":
			_, err = ingest.ImportPrices(ctx, &api.ImportPricesReq{RawBody: body})
		}
		var failure *errorx.Error
		if !errors.As(err, &failure) || failure.Code != errno.CodeUnavailable || attempt == 3 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt) * 250 * time.Millisecond):
		}
	}
	return err
}
