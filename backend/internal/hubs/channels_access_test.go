package hubs

import "testing"

const lamedbSample = `eDVB services /4/
transponders
00c00000:03f3:0001
	s 12663000:22000000:0:3:192:2:0:0
/
end
services
2ee3:00c00000:0441:0001:25:0
RTL Television
p:RTL Group,c:002ee3,C:1702,f:4
2b7a:00c00000:03f3:0001:25:0
zdf_neo HD
p:ZDFvision,c:002b7a,c:012b7b
0064:00c00000:0001:0001:1:0
Cached only
p:Test,c:00ff01
end
`

// "C:" is a conditional access system, lower case "c:" a cached stream id; and
// the transponders block before the services is not read as services.
func TestParseLamedbPay(t *testing.T) {
	pay, ok := parseLamedbPay([]byte(lamedbSample))
	if !ok || len(pay) != 1 {
		t.Fatalf("pay %v ok %v", pay, ok)
	}
	if !pay[identityOf("1:0:19:2EE3:441:1:C00000:0:0:0:")] {
		t.Fatalf("RTL must be pay: %v", pay)
	}
	if pay[identityOf("1:0:19:2B7A:3F3:1:C00000:0:0:0:")] || pay[identityOf("1:0:1:64:1:1:C00000:0:0:0:")] {
		t.Fatalf("free services marked: %v", pay)
	}
	// A file that is not a service list says nothing.
	if _, ok := parseLamedbPay([]byte("<html>no</html>")); ok {
		t.Fatal("a file without a services section must not count as read")
	}
}

// The identity ignores the service type and leading zeros, and is empty for a
// reference that is not a DVB service.
func TestIdentityOf(t *testing.T) {
	if identityOf("1:0:19:02EE3:441:1:C00000:0:0:0:") != identityOf("1:0:1:2EE3:0441:1:c00000:0:0:0:") {
		t.Fatal("same service, different spelling")
	}
	if identityOf("1:0:0:0:0:0:0:0:0:0:/media/hdd/movie/a.ts") != "" || identityOf("") != "" {
		t.Fatal("not a DVB service")
	}
}

func TestParentalConfigured(t *testing.T) {
	if !parentalConfigured([]byte("a=b\nconfig.ParentalControl.configured=true\nconfig.ParentalControl.servicepin.0=9999\n")) {
		t.Fatal("true")
	}
	if parentalConfigured([]byte("config.ParentalControl.configured=false\n")) || parentalConfigured(nil) {
		t.Fatal("false")
	}
}
