//go:build windows

package asi

func PlatformObservers() []Observer {
	return []Observer{WindowsNetworkObserver{}}
}
