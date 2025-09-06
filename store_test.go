package libsqlgoose_test

import (
	"context"
	"database/sql"
	"embed"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"

	"github.com/crhntr/libsqlgoose"
)

//go:embed testdata/*.sql
var testdata embed.FS

func TestFile(t *testing.T) {
	t.Parallel()
	logger, _, logVerbose := setupLogger(t, slog.LevelDebug)

	migrations, err := fs.Sub(testdata, "testdata")
	require.NoError(t, err)

	db, err := sql.Open("libsql", "file://"+filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)

	store := libsqlgoose.NewStoreWithName("lucy")

	provider, err := goose.NewProvider(libsqlgoose.Dialect, db, migrations, goose.WithLogger(logger), goose.WithVerbose(logVerbose), goose.WithStore(store))
	require.NoError(t, err)

	initialProviderStatus(t, provider)
	allTheWayUp(t, provider)
	downOne(t, provider)
}

func TestStandaloneWebsocket(t *testing.T) {
	t.Parallel()
	logger, _, logVerbose := setupLogger(t, slog.LevelDebug)

	port := setupContainer(t, t.Name())
	dbURL := "ws://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	migrationFiles, err := fs.Sub(testdata, "testdata")
	require.NoError(t, err)

	db := startDB(t, "libsql", dbURL)

	store := libsqlgoose.NewStoreWithName("lucy")

	provider, err := goose.NewProvider(libsqlgoose.Dialect, db, migrationFiles, goose.WithLogger(logger), goose.WithVerbose(logVerbose), goose.WithStore(store))
	require.NoError(t, err)

	initialProviderStatus(t, provider)
	allTheWayUp(t, provider)
	downOne(t, provider)
}

func TestStandaloneHTTP(t *testing.T) {
	t.Parallel()
	logger, _, logVerbose := setupLogger(t, slog.LevelDebug)

	migrationFiles, err := fs.Sub(testdata, "testdata")
	require.NoError(t, err)

	port := setupContainer(t, t.Name())
	dbURL := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	db := startDB(t, "libsql", dbURL)

	store := libsqlgoose.NewStoreWithName("lucy")

	provider, err := goose.NewProvider(libsqlgoose.Dialect, db, migrationFiles, goose.WithLogger(logger), goose.WithVerbose(logVerbose), goose.WithStore(store))
	require.NoError(t, err)

	initialProviderStatus(t, provider)
	allTheWayUp(t, provider)
	downOne(t, provider)
}

var pull = sync.OnceFunc(func() {
	pull := exec.CommandContext(context.Background(), "docker", "pull", "ghcr.io/tursodatabase/libsql-server:latest")
	pull.Stdout = os.Stdout
	pull.Stderr = os.Stdout
	if err := pull.Run(); err != nil {
		log.Println(err)
	}
})

func setupContainer(t *testing.T, containerName string) int {
	pull()
	if err := cleanupContainer(context.WithoutCancel(t.Context()), t.Output(), containerName); err != nil {
		t.Logf("failed to cleanup container: %v", err)
	}

	port := freePort(t)

	start := exec.CommandContext(t.Context(), "docker", "run", "--name", containerName, "-p", strconv.Itoa(port)+":8080", "-e", "SQLD_NODE=standalone", "ghcr.io/tursodatabase/libsql-server:latest")
	start.Stdout = t.Output()
	start.Stderr = t.Output()
	require.NoError(t, start.Start())
	t.Logf("sleeping for 2 seconds")
	time.Sleep(time.Second * 2)
	t.Cleanup(func() {
		if err := cleanupContainer(context.WithoutCancel(t.Context()), t.Output(), containerName); err != nil {
			t.Logf("failed to cleanup container: %v", err)
		}
	})

	return port
}

func startDB(t *testing.T, driver, dbURL string) *sql.DB {
	t.Helper()
	const maxTries = 5
	for try := 1; try <= maxTries; try++ {
		db, err := sql.Open(driver, dbURL)
		if retry(t, try, maxTries, err) {
			continue
		}
		if retry(t, try, maxTries, db.PingContext(t.Context())) {
			continue
		}
		t.Cleanup(func() {
			_ = db.Close()
		})
		return db
	}
	t.Fatal("failed to connect to database")
	return nil
}

func initialProviderStatus(t *testing.T, provider *goose.Provider) {
	t.Helper()
	stutusList, err := provider.Status(t.Context())
	require.NoError(t, err)
	assert.Len(t, stutusList, 2)
	for _, stat := range stutusList {
		assert.Equal(t, goose.StatePending, stat.State)
	}
}

func allTheWayUp(t *testing.T, provider *goose.Provider) {
	t.Helper()
	results, err := provider.Up(t.Context())
	require.NoError(t, err)
	assert.Len(t, results, 2)
	for i, res := range results {
		assert.Nil(t, res.Error)
		assert.EqualValues(t, i+1, res.Source.Version)
		assert.EqualValues(t, "up", res.Direction)
	}
}

func downOne(t *testing.T, provider *goose.Provider) {
	t.Helper()
	result, err := provider.Down(t.Context())
	require.NoError(t, err)
	assert.Nil(t, result.Error)
	assert.EqualValues(t, 2, result.Source.Version)
	assert.EqualValues(t, "down", result.Direction)
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, listener.Close())
	addr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok)
	return addr.Port
}

func setupLogger(t *testing.T, logLevel slog.Level) (*log.Logger, *slog.Logger, bool) {
	t.Helper()
	var logVerbose = logLevel < slog.LevelInfo
	logHandler := slog.NewJSONHandler(t.Output(), &slog.HandlerOptions{
		Level: logLevel,
	})
	structLogger := slog.New(logHandler)
	return slog.NewLogLogger(logHandler, logLevel), structLogger, logVerbose
}

func retry(t *testing.T, try, maxTries int, err error) bool {
	t.Helper()
	if err == nil {
		return false
	}
	if try != maxTries {
		t.Logf("try #%d failed: %s", try, err)
		time.Sleep(time.Duration(try) * time.Second / 2)
		return true
	} else {
		t.Fatalf("try #%d failed: %s", try, err)
		return false
	}
}

func cleanupContainer(ctx context.Context, out io.Writer, containerName string) error {
	kill := exec.CommandContext(ctx, "docker", "rm", "-f", containerName)
	kill.Stdout = out
	kill.Stderr = out
	return kill.Run()
}
