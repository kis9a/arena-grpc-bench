package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	_ "net/http/pprof"
	"runtime"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	benchv1 "github.com/kis9a/arena-grpc-bench/gen/bench/v1"
)

type server struct {
	benchv1.UnimplementedEchoServiceServer
	spin bool
}

func busyLoop(micros uint32) {
	if micros == 0 {
		return
	}
	// 擬似CPU負荷：指定時間までスピン
	target := time.Now().Add(time.Duration(micros) * time.Microsecond)
	for time.Now().Before(target) {
		_ = 1 + 1
	}
}

func (s *server) Echo(ctx context.Context, req *benchv1.EchoRequest) (*benchv1.EchoResponse, error) {
	if s.spin {
		busyLoop(req.GetCpuMicros())
	}
	payload := materializeResponsePayload(req.GetPayload(), req.GetClones())
	return &benchv1.EchoResponse{
		Payload:        payload,
		Id:             uuid.NewString(),
		ServerUnixNano: time.Now().UnixNano(),
	}, nil
}

func (s *server) EchoStream(stream benchv1.EchoService_EchoStreamServer) error {
	for {
		req, err := stream.Recv()
		if err != nil {
			return err
		}
		if s.spin {
			busyLoop(req.GetCpuMicros())
		}
		payload := materializeResponsePayload(req.GetPayload(), req.GetClones())
		resp := &benchv1.EchoResponse{
			Payload:        payload,
			Id:             uuid.NewString(),
			ServerUnixNano: time.Now().UnixNano(),
		}
		if err := stream.Send(resp); err != nil {
			return err
		}
	}
}

func main() {
	var (
		addr      = flag.String("listen", ":50051", "listen address")
		tlsCert   = flag.String("tls-cert", "", "TLS cert path (PEM). empty=insecure")
		tlsKey    = flag.String("tls-key", "", "TLS key path (PEM)")
		workers   = flag.Int("workers", runtime.NumCPU(), "GOMAXPROCS / worker hint")
		enableCPU = flag.Bool("cpu", false, "enable server-side CPU spin via cpu_micros")
		pprofAddr = flag.String("pprof", "localhost:6060", "pprof HTTP server address")
	)
	flag.Parse()
	runtime.GOMAXPROCS(*workers)

	// pprof server
	if *pprofAddr != "" {
		go func() {
			log.Printf("pprof server listening on %s", *pprofAddr)
			if err := http.ListenAndServe(*pprofAddr, nil); err != nil {
				log.Printf("pprof server error: %v", err)
			}
		}()
	}

	var opts []grpc.ServerOption
	if *tlsCert != "" && *tlsKey != "" {
		creds, err := credentials.NewServerTLSFromFile(*tlsCert, *tlsKey)
		if err != nil {
			log.Fatalf("tls: %v", err)
		}
		opts = append(opts, grpc.Creds(creds))
	}

	lis, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	s := grpc.NewServer(opts...)
	benchv1.RegisterEchoServiceServer(s, &server{spin: *enableCPU})

	log.Printf("gRPC server listening on %s (tls=%v, cpu_spin=%v, GOMAXPROCS=%d)",
		*addr, *tlsCert != "" && *tlsKey != "", *enableCPU, runtime.GOMAXPROCS(0))
	if err := s.Serve(lis); err != nil {
		log.Fatalf("serve: %v", err)
	}
}
