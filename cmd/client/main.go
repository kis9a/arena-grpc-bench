package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	hdr "github.com/HdrHistogram/hdrhistogram-go"
	"golang.org/x/time/rate"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	benchv1 "github.com/kis9a/arena-grpc-bench/gen/bench/v1"
)

type result struct {
	latency time.Duration
	err     error
	bytes   int
}

func main() {
	var (
		target     = flag.String("target", "127.0.0.1:50051", "server host:port")
		conns      = flag.Int("conns", 16, "number of client connections (pools)")
		clients    = flag.Int("clients", 128, "number of concurrent workers (goroutines)")
		qps        = flag.Float64("qps", 1000, "overall QPS (0 = unlimited)")
		payload    = flag.Int("payload", 512, "payload bytes per request")
		clones     = flag.Uint("clones", 1, "number of payload clones to request on the server")
		cpuMicros  = flag.Uint("cpu-micros", 0, "server-side cpu spin micros for each request")
		duration   = flag.Duration("duration", 30*time.Second, "benchmark duration")
		warmup     = flag.Duration("warmup", 5*time.Second, "warmup duration")
		stream     = flag.Bool("stream", false, "use bidi streaming")
		tlsEnable  = flag.Bool("tls", false, "use TLS")
		skipVerify = flag.Bool("insecure-skip-verify", true, "skip TLS verification (demo)")
	)
	flag.Parse()

	dialOpts := []grpc.DialOption{
		grpc.WithBlock(),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(128<<20), grpc.MaxCallSendMsgSize(128<<20)),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		}),
	}
	if *tlsEnable {
		tconf := &tls.Config{InsecureSkipVerify: *skipVerify} // デモ用途
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(credentials.NewTLS(tconf)))
	} else {
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}

	// connection pool
	connections := make([]*grpc.ClientConn, *conns)
	for i := 0; i < *conns; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cc, err := grpc.DialContext(ctx, *target, dialOpts...)
		if err != nil {
			cancel()
			log.Fatalf("dial: %v", err)
		}
		cancel()
		connections[i] = cc
	}
	defer func() {
		for _, cc := range connections {
			_ = cc.Close()
		}
	}()

	clientsPerConn := int(math.Max(1, math.Round(float64(*clients)/float64(*conns))))
	log.Printf("Target=%s conns=%d clients=%d (≈%d/conn) qps=%.1f payload=%dB stream=%v duration=%s warmup=%s tls=%v",
		*target, *conns, *clients, clientsPerConn, *qps, *payload, *stream, *duration, *warmup, *tlsEnable)

	// rate limiter
	var limiter *rate.Limiter
	if *qps > 0 {
		limiter = rate.NewLimiter(rate.Limit(*qps), int(math.Max(1, *qps/10)))
	}

	// histogram for latency
	h := hdr.New(1, int64(10*time.Second/time.Microsecond), 3) // 1µs〜10s, 3桁精度

	var total, errs, bytes uint64

	pickConn := func(i int) *grpc.ClientConn { return connections[i%len(connections)] }

	payloadBuf := make([]byte, *payload)
	rand.New(rand.NewSource(time.Now().UnixNano())).Read(payloadBuf)

	results := make(chan result, 1024)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// warmup
	warmupCtx, warmCancel := context.WithTimeout(ctx, *warmup)
	runWorkers(warmupCtx, *clients, *stream, limiter, payloadBuf, uint32(*cpuMicros), uint32(*clones), pickConn, results)
	// drain warmup results
drain:
	for {
		select {
		case <-warmupCtx.Done():
			break drain
		case <-results:
		default:
			break drain
		}
	}
	warmCancel()

	// main run
	runCtx, runCancel := context.WithTimeout(ctx, *duration)
	defer runCancel()

	go func() {
		for {
			select {
			case <-runCtx.Done():
				return
			case r := <-results:
				if r.err != nil {
					atomic.AddUint64(&errs, 1)
					continue
				}
				atomic.AddUint64(&total, 1)
				atomic.AddUint64(&bytes, uint64(r.bytes))
				_ = h.RecordValue(int64(r.latency / time.Microsecond))
			}
		}
	}()

	runWorkers(runCtx, *clients, *stream, limiter, payloadBuf, uint32(*cpuMicros), uint32(*clones), pickConn, results)
	<-runCtx.Done()
	time.Sleep(200 * time.Millisecond) // residual

	// summarize
	ok := atomic.LoadUint64(&total)
	er := atomic.LoadUint64(&errs)
	bt := atomic.LoadUint64(&bytes)
	dur := *duration

	lat := func(p float64) time.Duration {
		return time.Duration(h.ValueAtQuantile(p)) * time.Microsecond
	}

	fmt.Println("==== Summary ====")
	fmt.Printf("Requests:   %d ok, %d errors\n", ok, er)
	fmt.Printf("Duration:    %s\n", dur)
	fmt.Printf("Throughput:  %.1f req/s\n", float64(ok)/dur.Seconds())
	fmt.Printf("Ingress:     %.2f MiB/s\n", float64(bt)/(1024*1024)/dur.Seconds())
	fmt.Printf("Latency:     min %s  p50 %s  p90 %s  p95 %s  p99 %s  p99.9 %s  max %s\n",
		time.Duration(h.Min())*time.Microsecond,
		lat(50), lat(90), lat(95), lat(99), lat(99.9),
		time.Duration(h.Max())*time.Microsecond)
}

func runWorkers(ctx context.Context, n int, stream bool, limiter *rate.Limiter, payload []byte, cpuMicros uint32, clones uint32,
	pickConn func(i int) *grpc.ClientConn, out chan<- result,
) {
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		cc := pickConn(i)
		client := benchv1.NewEchoServiceClient(cc)
		go func(id int) {
			defer wg.Done()
			if stream {
				runStream(ctx, client, limiter, payload, cpuMicros, clones, out)
			} else {
				runUnary(ctx, client, limiter, payload, cpuMicros, clones, out)
			}
		}(i)
	}
	go func() {
		wg.Wait()
	}()
}

func allow(l *rate.Limiter, ctx context.Context) error {
	if l == nil {
		return nil
	}
	return l.Wait(ctx)
}

func runUnary(ctx context.Context, cli benchv1.EchoServiceClient, limiter *rate.Limiter, payload []byte, cpuMicros uint32, clones uint32, out chan<- result) {
	for {
		if ctx.Err() != nil {
			return
		}
		if err := allow(limiter, ctx); err != nil {
			return
		}
		req := &benchv1.EchoRequest{Payload: payload, CpuMicros: cpuMicros, Clones: clones}
		start := time.Now()
		resp, err := cli.Echo(ctx, req)
		lat := time.Since(start)
		if err != nil {
			out <- result{err: err}
			continue
		}
		out <- result{latency: lat, bytes: len(resp.GetPayload())}
	}
}

func runStream(ctx context.Context, cli benchv1.EchoServiceClient, limiter *rate.Limiter, payload []byte, cpuMicros uint32, clones uint32, out chan<- result) {
	stream, err := cli.EchoStream(ctx)
	if err != nil {
		out <- result{err: err}
		return
	}
	defer stream.CloseSend()

	type pending struct {
		start time.Time
	}
	inflight := make(chan pending, 1024)

	// sender
	go func() {
		for {
			if ctx.Err() != nil {
				return
			}
			if err := allow(limiter, ctx); err != nil {
				return
			}
			p := pending{start: time.Now()}
			if err := stream.Send(&benchv1.EchoRequest{Payload: payload, CpuMicros: cpuMicros, Clones: clones}); err != nil {
				out <- result{err: err}
				return
			}
			inflight <- p
		}
	}()

	// receiver
	for {
		if ctx.Err() != nil {
			return
		}
		resp, err := stream.Recv()
		if err != nil {
			out <- result{err: err}
			return
		}
		p := <-inflight
		out <- result{latency: time.Since(p.start), bytes: len(resp.GetPayload())}
	}
}
