# YouTube Transcription Service - System Design

A self-hosted YouTube transcription service built with Go, OpenAI Whisper, and HTMX.

## Architecture Overview

The system consists of three main components deployed via Docker Compose:

```
┌──────────────┐    POST /job        ┌──────────────┐
│   Frontend   │ ──────────────────▶ │   Go API     │
│   (HTMX)     │  job JSON           │  Backend     │
└──────────────┘                     │ (port 8081)  │
▲    GET /job/:id               │              │
│  status polling               └──────┬───────┘
│                                      │ HTTP POST (WAV)
┌──────────────────┐                   ▼
│    Nginx         │           ┌──────────────┐
│  Static Files    │           │   Whisper    │
│  & Proxy         │           │   Service    │
└──────────────────┘           │ (port 80)    │
                               └──────────────┘
```

### Component Details

#### 1. Go API Backend (`api/main.go`)
- **Port**: 8081
- **Responsibilities**:
  - Job management with in-memory storage
  - YouTube audio download using `yt-dlp`
  - Audio conversion using `ffmpeg` (to 16kHz WAV)
  - Transcription via HTTP calls to Whisper service
  - File storage in `/data` volume
- **Key Features**:
  - RESTful API with `/job` and `/job/:id` endpoints
  - Asynchronous job processing with goroutines
  - Status tracking: `queued` → `downloading` → `transcribing` → `done`

#### 2. Whisper Transcription Service
- **Container**: `ghcr.io/mutablelogic/go-whisper`
- **Port**: 80 (internal)
- **Models**: Configurable (default: `ggml-tiny.bin` for development)
- **API**: OpenAI-compatible HTTP interface
- **Volume**: `/data` for model caching

#### 3. Frontend (HTMX + Tailwind CSS)
- **File**: `frontend/index.html`
- **Features**:
  - Pure HTML with HTMX for dynamic behavior
  - Real-time job status polling (every 3 seconds)
  - Glass-morphism design with Tailwind CSS
  - Copy to clipboard and download functionality
- **Served by**: Nginx proxy

#### 4. Nginx Reverse Proxy
- **Configuration**: `nginx.conf`
- **Routes**:
  - `/` → Frontend static files
  - `/job*` → Go API backend
  - `/files/*` → Transcript downloads from `/data` volume

## Data Flow

1. **Job Creation**: User submits YouTube URL via frontend form
2. **Audio Download**: API downloads video using `yt-dlp | ffmpeg` pipeline
3. **Audio Processing**: Convert to 16kHz mono WAV format
4. **Transcription**: Send WAV file to Whisper service via HTTP POST
5. **Result Storage**: Save transcript to `/data/JOB_ID.txt`
6. **Status Updates**: Frontend polls for job completion
7. **File Delivery**: Nginx serves transcript files from `/data` volume

## Configuration Structure

### Environment Files
- `config/default.env`: Non-secret defaults (timezone, user IDs, paths)
- `config/secrets.env`: Sensitive configuration (API keys, passwords)
- `config/secrets.env.example`: Template for secrets setup

### Docker Compose Variants
- `docker-compose.local.yml`: Minimal development setup (port 8080)
- `docker-compose.server.yml`: Production deployment with nginx proxy manager
- `docker-compose.yml`: Full production with additional services

## Storage and Persistence

### Volumes
- `whisper-models/`: Cached Whisper model files
- `transcripts/`: Job outputs and metadata
  - `JOB_ID.txt`: Transcript text files
  - `JOB_ID.wav`: Processed audio files (temporary)
  - `jobs/JOB_ID.json`: Job metadata and status

### File Structure
```
/data/
├── JOB_ID.txt          # Final transcript
├── JOB_ID.wav          # Processed audio (temporary)
└── jobs/
    └── JOB_ID.json     # Job metadata
```

## API Specification

### Endpoints

#### `POST /job`
Creates a new transcription job.

**Request**:
```json
{
  "url": "https://youtube.com/watch?v=VIDEO_ID"
}
```

**Response**:
```json
{
  "id": "uuid-string",
  "status": "queued"
}
```

#### `GET /job/:id`
Retrieves job status and results.

**Response**:
```json
{
  "id": "uuid-string",
  "status": "done",
  "text": "Full transcript text...",
  "file": "/files/uuid-string.txt"
}
```

### Status Values
- `queued`: Job created, waiting to start
- `downloading`: Downloading and processing audio
- `transcribing`: Sending to Whisper service
- `done`: Completed successfully
- `error`: Failed (with error message)

## Deployment Options

### Local Development
```bash
./scripts/test_locally.sh
# or
docker-compose -f docker-compose.local.yml up --build
```

### Server Deployment
```bash
# Copy docker-compose.server.yml to your server
docker compose -f docker-compose.server.yml up -d --build
```

### Manual Go Development
```bash
cd api
go mod tidy
go run main.go
```

## Performance Considerations

### Memory Requirements
- **Whisper Models**:
  - `tiny`: ~1GB RAM, fastest
  - `small`: ~2GB RAM, good quality
  - `medium`: ~5GB RAM, better quality
  - `large`: ~10GB RAM, best quality

### Processing Time
- Download: 10-30 seconds (varies by video length/quality)
- Transcription: 1-5x real-time (depends on model size and hardware)

### Scalability Limitations
- In-memory job storage (jobs lost on restart)
- Synchronous processing (one job at a time per instance)
- No job queue or persistence layer

## Security Considerations

- No authentication or rate limiting
- Processes arbitrary YouTube URLs
- Temporary files stored in container filesystem
- Environment variables for sensitive configuration
- Network isolation via Docker internal networking

## Testing and Monitoring

### Manual Testing
```bash
# Test API directly
curl -X POST http://localhost:8081/job \
  -H "Content-Type: application/json" \
  -d '{"url":"https://youtube.com/watch?v=VIDEO_ID"}'

# Check job status
curl http://localhost:8081/job/JOB_ID
```

### Log Monitoring
```bash
# View all service logs
docker compose logs -f

# View specific service logs
docker compose logs -f api
docker compose logs -f whisper
```

## Future Enhancements

### Planned Improvements
- Persistent job storage (database)
- Job queue with Redis/RabbitMQ
- User authentication and rate limiting
- WebSocket for real-time progress updates
- Support for multiple file formats (SRT, VTT)
- Batch processing capabilities

### Optional Features
- Speaker diarization (who spoke when)
- GPU acceleration for faster transcription
- Cloud storage integration (S3, GCS)
- Webhook notifications for job completion
- Web-based job history and management

## Dependencies

### Go Backend
- `github.com/google/uuid`: Unique job identifiers
- Standard library only (net/http, os/exec, etc.)

### System Dependencies (in API container)
- `yt-dlp`: YouTube video/audio downloading
- `ffmpeg`: Audio format conversion and processing
- `curl`: HTTP requests to Whisper service

### Frontend Dependencies
- HTMX: Dynamic HTML behavior
- Tailwind CSS: Styling framework
- Lucide icons: SVG icon library