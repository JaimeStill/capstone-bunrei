module github.com/JaimeStill/capstone-bunrei

go 1.27.4

require (
	github.com/JaimeStill/capstone-bunrei/client v0.0.0-00010101000000-000000000000
	github.com/nats-io/nats.go v1.56.0
	github.com/standards-lab/docinfer v0.7.0
	github.com/standards-lab/docinfer/postgres v0.1.4
	github.com/standards-lab/docproc v0.10.0
	github.com/standards-lab/docproc/postgres v0.1.8
	github.com/standards-lab/docproc/storage v0.1.8
	github.com/standards-lab/go-ai v0.6.0
	github.com/standards-lab/go-core v0.14.0
	github.com/standards-lab/go-database v0.13.0
	github.com/standards-lab/go-database/postgres v0.7.0
	github.com/standards-lab/go-messaging v0.6.0
	github.com/standards-lab/go-messaging/nats v0.6.0
	github.com/standards-lab/go-messaging/postgres v0.5.0
	github.com/standards-lab/go-storage v0.8.0
	github.com/standards-lab/go-storage/s3 v0.3.0
	github.com/standards-lab/go-web-sdk v0.20.0
	github.com/standards-lab/sqlate v0.8.0
	github.com/standards-lab/sqlate/postgres v0.9.0
)

require (
	github.com/aws/aws-sdk-go-v2 v1.48.0 // indirect
	github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream v1.7.27 // indirect
	github.com/aws/aws-sdk-go-v2/credentials v1.21.0 // indirect
	github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager v0.5.7 // indirect
	github.com/aws/aws-sdk-go-v2/internal/configsources v1.5.12 // indirect
	github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 v2.8.12 // indirect
	github.com/aws/aws-sdk-go-v2/internal/v4a v1.5.12 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding v1.13.25 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/checksum v1.11.13 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/presigned-url v1.14.12 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/s3shared v1.20.12 // indirect
	github.com/aws/aws-sdk-go-v2/service/s3 v1.114.10 // indirect
	github.com/aws/smithy-go v1.28.9 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/pgx/v5 v5.13.0 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/klauspost/compress v1.20.0 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/JaimeStill/capstone-bunrei/client => ./client

replace github.com/standards-lab/docinfer => ../../architecture/docinfer
