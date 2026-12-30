package routes

import (
	"cmp"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/go-jose/go-jose/v3"
	josejwt "github.com/go-jose/go-jose/v3/jwt"
	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/db/postgres/migrations"
	authpkg "github.com/itsLeonB/cardstack/backend/internal/adapters/http/auth"
	httpapi "github.com/itsLeonB/cardstack/backend/internal/adapters/http/huma"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/http/ratelimit"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	"github.com/itsLeonB/cardstack/backend/internal/provider"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// testImageBase is the configured image base address (IMAGE_BASE_URL) the
// feature tests serve hosted keys under.
const testImageBase = "https://img.example.test"

const (
	testIssuer = "https://cardstack.clerk.accounts.dev"
	testOrigin = "https://cardstack.example"
	// testAdminOrigin is the Admin app's origin (ADMIN_CLIENT_URLS).
	testAdminOrigin = "http://localhost:3001"
	testKeyID       = "ins_test"
)

var testSigningKey = sync.OnceValues(func() (*rsa.PrivateKey, error) {
	return rsa.GenerateKey(rand.Reader, 2048)
})

// testAPI is the whole API over a real local Postgres (docs/adr/0005: feature
// tests run against the full real stack). Tokens are real RS256 JWTs checked by
// the real ClerkVerifier; only the fetch of Clerk's published keys is faked, so
// the tests need no network access to Clerk. See
// internal/domain/repository/repository_test_helper_test.go for how to start a
// matching Postgres 18 locally.
type testAPI struct {
	batch *mocks.MockBatchEmbedder
	humatest.TestAPI
	db  *gorm.DB
	key *rsa.PrivateKey
	// embedder fakes the embedding provider behind POST /scan/match, and model
	// is the embedding model that API searches.
	embedder *mocks.MockImageEmbedder
	model    string
	// store fakes the image bucket behind the admin card image routes, and
	// photos the private photo bucket behind the scan photo upload addresses.
	store  *mocks.MockObjectStore
	photos *mocks.MockObjectStore
}

// newTestAPI deliberately truncates no tables: this database is shared with
// other packages' tests, which `go test ./...` runs concurrently in separate
// processes. Each test uses uuid-suffixed subjects and emails instead. Its
// per-user limits are high enough that no other test meets them.
func newTestAPI(t *testing.T) testAPI {
	t.Helper()

	unreachable := config.Tier{PerMinute: 1_000_000, Burst: 1_000_000}
	return newTestAPIWithLimits(t, ratelimit.NewLimits(config.RateLimit{User: unreachable, Search: unreachable, Facets: unreachable, Shared: unreachable}, time.Now))
}

func newTestAPIWithLimits(t *testing.T, limits ratelimit.Limits) testAPI {
	t.Helper()
	return newTestAPIWith(t, limits, nil, 0)
}

// newTestAPIWithEmptyThreshold is the API with the match empty rule set to
// emptyThreshold; every other test runs with the rule off.
func newTestAPIWithEmptyThreshold(t *testing.T, emptyThreshold float64) testAPI {
	t.Helper()

	unreachable := config.Tier{PerMinute: 1_000_000, Burst: 1_000_000}
	return newTestAPIWith(t, ratelimit.NewLimits(config.RateLimit{User: unreachable, Search: unreachable, Facets: unreachable, Shared: unreachable}, time.Now), nil, emptyThreshold)
}

// newTestAPIWithAdmins is the API as booted with ADMIN_EMAILS set to emails
// (and the R2 settings present); nil emails leaves the admin routes off.
func newTestAPIWithAdmins(t *testing.T, emails []string) testAPI {
	t.Helper()

	unreachable := config.Tier{PerMinute: 1_000_000, Burst: 1_000_000}
	return newTestAPIWith(t, ratelimit.NewLimits(config.RateLimit{User: unreachable, Search: unreachable, Facets: unreachable, Shared: unreachable}, time.Now), emails, 0)
}

// newTestAPIWithoutPhotoBucket is the API as booted with no SCAN_PHOTO_R2_*
// settings, so the scan photo upload call is refused.
func newTestAPIWithoutPhotoBucket(t *testing.T) testAPI {
	t.Helper()

	unreachable := config.Tier{PerMinute: 1_000_000, Burst: 1_000_000}
	return newTestAPIWithPhotoBucket(t, ratelimit.NewLimits(config.RateLimit{User: unreachable, Search: unreachable, Facets: unreachable, Shared: unreachable}, time.Now), nil, 0, false, false)
}

func newTestAPIWith(t *testing.T, limits ratelimit.Limits, adminEmails []string, emptyThreshold float64) testAPI {
	t.Helper()
	return newTestAPIWithPhotoBucket(t, limits, adminEmails, emptyThreshold, true, false)
}

// newTestAPIInPreview is the API as booted with APP_ENV=preview, where an
// unknown Auth Identity adopts the one User with its email.
func newTestAPIInPreview(t *testing.T) testAPI {
	t.Helper()

	unreachable := config.Tier{PerMinute: 1_000_000, Burst: 1_000_000}
	return newTestAPIWithPhotoBucket(t, ratelimit.NewLimits(config.RateLimit{User: unreachable, Search: unreachable, Facets: unreachable, Shared: unreachable}, time.Now), nil, 0, true, true)
}

func newTestAPIWithPhotoBucket(t *testing.T, limits ratelimit.Limits, adminEmails []string, emptyThreshold float64, photoBucket, adoptByEmail bool, worker ...config.CatalogWorker) testAPI {
	t.Helper()

	db, sqlDB := openTestDB(t)
	migrateTestDB(t, sqlDB)

	key, err := testSigningKey()
	require.NoError(t, err)
	keys := mocks.NewMockKeySource(t)
	keys.EXPECT().FindKey(mock.Anything, testKeyID).
		Return(&clerk.JSONWebKey{Key: &key.PublicKey, KeyID: testKeyID, Algorithm: "RS256", Use: "sig"}, nil).Maybe()

	ds := &provider.DataSources{Gorm: db, SQL: sqlDB}
	images := mapper.NewImageHost(testImageBase)
	embedder := mocks.NewMockImageEmbedder(t)
	batches := mocks.NewMockBatchEmbedder(t)
	// A model name of its own keeps this API's search to the embeddings its
	// test stores, whatever other tests leave in the shared table.
	settings := service.MatchSettings{Model: "test-" + uuid.NewString(), Threshold: 0.85, Margin: 0.03, EmptyThreshold: emptyThreshold, ReprintDelta: 0.05}
	store := mocks.NewMockObjectStore(t)
	photos := mocks.NewMockObjectStore(t)
	var photoStore provider.ScanPhotoStore
	if photoBucket {
		photoStore = photos
	}
	var workerSettings config.CatalogWorker
	if len(worker) > 0 {
		workerSettings = worker[0]
	}
	binder := provider.ProvideBinderService(ds, images)
	services := provider.ProvideServices(
		authpkg.NewClerkVerifier(testIssuer, []string{testOrigin}, []string{testAdminOrigin}, keys),
		provider.ProvideUserService(ds, provider.ProvideUserRepository(ds), provider.ProvideIdentityCache(), service.AdoptByEmail(adoptByEmail)),
		provider.ProvideCatalogService(ds, images),
		provider.ProvideCollectionService(ds),
		provider.ProvideSharedCollectionService(ds, images),
		provider.ProvideSharedWishlistService(ds, images),
		provider.ProvideSharedInventoryService(ds, provider.ProvideInventoryService(ds, images)),
		provider.ProvideInventoryService(ds, images),
		binder,
		provider.ProvideBinderSlotService(ds),
		provider.ProvideMatchService(ds, images, embedder, settings),
		provider.ProvideAdminSetService(ds, images),
		provider.ProvideCardAdminService(ds, images, store),
		provider.ProvideCardMergeService(ds, images),
		provider.ProvideScanPhotoService(photoStore),
		provider.ProvideScanFeedbackService(ds, photoStore),
		provider.ProvideScanReviewService(ds, photoStore, images, embedder, settings),
		provider.ProvideWishlistService(ds, images),
		provider.ProvideTradeService(ds, images),
		provider.ProvideCatalogRunService(ds, workerSettings, settings),
		provider.ProvideCardIngestionService(ds, store, images),
		provider.ProvideDeckService(ds, images),
		provider.ProvidePlayedMatchService(ds),
		provider.ProvideEventService(ds),
	)

	_, api := humatest.New(t, httpapi.NewConfig())
	require.NoError(t, RegisterRoutes(api, services, limits, adminEmails))

	return testAPI{batch: batches, TestAPI: api, db: db, key: key, embedder: embedder, model: settings.Model, store: store, photos: photos}
}

func openTestDB(t *testing.T) (*gorm.DB, *sql.DB) {
	t.Helper()

	dsn := "host=" + envOr("DB_HOST", "localhost") +
		" port=" + envOr("DB_PORT", "5432") +
		" user=" + envOr("DB_USER", "cardstack") +
		" password=" + envOr("DB_PASSWORD", "cardstack") +
		" dbname=" + envOr("DB_NAME", "cardstack") +
		" sslmode=disable"

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err, "connecting to test postgres")
	sqlDB, err := db.DB()
	require.NoError(t, err)
	// Each test opens its own pool; unclosed pools exhaust Postgres's
	// connection limit once enough tests run in one `go test ./...`.
	t.Cleanup(func() { _ = sqlDB.Close() })

	return db, sqlDB
}

func migrateTestDB(t *testing.T, sqlDB *sql.DB) {
	t.Helper()

	require.NoError(t, migrations.Up(t.Context(), sqlDB))
}

func envOr(key, fallback string) string {
	return cmp.Or(os.Getenv(key), fallback)
}

// validClaims is a session token Clerk would mint for a brand-new user of the
// test instance and origin.
func validClaims() map[string]any {
	now := time.Now()
	id := uuid.NewString()
	return map[string]any{
		"iss":   testIssuer,
		"sub":   "user_" + id,
		"azp":   testOrigin,
		"iat":   now.Add(-time.Minute).Unix(),
		"nbf":   now.Add(-time.Minute).Unix(),
		"exp":   now.Add(20 * time.Minute).Unix(),
		"email": id + "@example.com",
		"name":  "Test User",
	}
}

func (a testAPI) sign(t *testing.T, claims map[string]any) string {
	t.Helper()

	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: a.key, KeyID: testKeyID}},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", testKeyID),
	)
	require.NoError(t, err)
	token, err := josejwt.Signed(signer).Claims(claims).CompactSerialize()
	require.NoError(t, err)

	return token
}

// newUserToken returns a valid token for a user who has never called the API.
func (a testAPI) newUserToken(t *testing.T) string {
	t.Helper()
	return a.sign(t, validClaims())
}

// userTokenFor is a token for email minted for the user app, which is the
// origin of every ordinary sign-in.
func (a testAPI) userTokenFor(t *testing.T, email string) string {
	t.Helper()
	claims := validClaims()
	claims["email"] = email
	return a.sign(t, claims)
}

// bearer is the Authorization header carrying token.
func bearer(token string) string {
	return "Authorization: Bearer " + strings.TrimSpace(token)
}
