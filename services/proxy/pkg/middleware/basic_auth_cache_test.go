package middleware

import (
	"net/http"
	"net/http/httptest"
	"time"

	userv1beta1 "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"

	"github.com/opencloud-eu/opencloud/pkg/log"
	"github.com/opencloud-eu/opencloud/services/proxy/pkg/user/backend"
	"github.com/opencloud-eu/opencloud/services/proxy/pkg/user/backend/mocks"
)

var _ = Describe("Basic auth with a cache", Label("BasicAuthenticator"), func() {
	var (
		ub            *mocks.UserBackend
		authenticator BasicAuthenticator
	)
	user := &userv1beta1.User{
		Id:       &userv1beta1.UserId{Idp: "IdpId", OpaqueId: "OpaqueId"},
		Username: "testuser",
		Mail:     "testuser@example.com",
	}
	request := func(login, password string) AuthenticationResult {
		req := httptest.NewRequest(http.MethodGet, "http://example.com/remote.php/dav/files/testuser", http.NoBody)
		req.SetBasicAuth(login, password)
		return authenticator.Authenticate(req)
	}

	BeforeEach(func() {
		ub = &mocks.UserBackend{}
		ub.On("Authenticate", mock.Anything, "testuser", "testpassword").Return(user, "", nil)
		ub.On("Authenticate", mock.Anything, mock.Anything, mock.Anything).Return(nil, "", backend.ErrAccountNotFound)
		authenticator = BasicAuthenticator{
			Logger:       log.NewLogger(),
			UserProvider: ub,
			Cache:        NewBasicAuthCache(200*time.Millisecond, 100),
		}
	})

	It("verifies the password once and then serves the same credentials from the cache", func() {
		for range 5 {
			Expect(request("testuser", "testpassword").State).To(Equal(AuthenticationSucceeded))
		}
		ub.AssertNumberOfCalls(GinkgoT(), "Authenticate", 1)
	})

	It("never caches a failed verification", func() {
		for range 3 {
			Expect(request("testuser", "wrong").State).To(Equal(AuthenticationFailed))
		}
		ub.AssertNumberOfCalls(GinkgoT(), "Authenticate", 3)
	})

	It("does not accept another password for a cached user", func() {
		Expect(request("testuser", "testpassword").State).To(Equal(AuthenticationSucceeded))
		Expect(request("testuser", "testpassword2").State).To(Equal(AuthenticationFailed))
	})

	It("verifies again after the TTL, even if the entry was used meanwhile", func() {
		Expect(request("testuser", "testpassword").State).To(Equal(AuthenticationSucceeded))
		time.Sleep(120 * time.Millisecond)
		Expect(request("testuser", "testpassword").State).To(Equal(AuthenticationSucceeded)) // hit, no touch
		time.Sleep(120 * time.Millisecond)
		Expect(request("testuser", "testpassword").State).To(Equal(AuthenticationSucceeded))
		ub.AssertNumberOfCalls(GinkgoT(), "Authenticate", 2)
	})

	It("is disabled with a TTL of 0", func() {
		authenticator.Cache = NewBasicAuthCache(0, 100)
		Expect(authenticator.Cache).To(BeNil())
		for range 3 {
			Expect(request("testuser", "testpassword").State).To(Equal(AuthenticationSucceeded))
		}
		ub.AssertNumberOfCalls(GinkgoT(), "Authenticate", 3)
	})
})
