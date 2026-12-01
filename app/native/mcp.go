package native

/*
#include "native.h"
*/
import "C"
import "kvm/app/engine"

func MCP(sid, connection, status string, active, enabled, pending bool) {
	a, fa := str(sid)
	defer fa()
	b, fb := str(connection)
	defer fb()
	c, fc := str(status)
	defer fc()
	C.ND_MCP(a, b, c, boolean(active), boolean(enabled), boolean(pending))
}
func WorkList(sid string, items []engine.WorkItem, closing bool, notice string) {
	a, fa := str(sid)
	defer fa()
	b, fb := str(notice)
	defer fb()
	C.ND_WorkBegin(a, boolean(closing), b)
	for _, item := range items {
		func() {
			id, fid := str(item.ID)
			defer fid()
			kind, fk := str(item.Kind)
			defer fk()
			state, fs := str(item.State)
			defer fs()
			label, fl := str(item.Label)
			defer fl()
			C.ND_WorkAdd(a, id, kind, state, label)
		}()
	}
}
func WorkDetail(sid, detail string) {
	a, fa := str(sid)
	defer fa()
	b, fb := str(detail)
	defer fb()
	C.ND_WorkDetail(a, b)
}
func RequestClose(sid string) { a, fa := str(sid); defer fa(); C.ND_RequestClose(a) }
