package rpc

// AllowLoopbackForTest permits connecting to loopback httptest servers in tests.
func AllowLoopbackForTest(s *MusicDiscoverService) {
	s.allowLoopbackForTest()
}
