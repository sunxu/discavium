package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"
)

// 明确映射私有观察字段；仅隔离试验，不启用任何生产快路径。
type experimentObservation struct {
	Storage, Binding, Version, Scan, Size, Mtime int64
	Path, Key, Root, RootKey string
}

func experimentFreezeObservation(x verifySource) experimentObservation {
	return experimentObservation{x.storage,x.binding,x.version,x.scan,x.size,x.mtime,x.path,x.key,x.root,x.rootKey}
}
func (x experimentObservation) thaw() verifySource {
	return verifySource{x.Storage,x.Binding,x.Version,x.Scan,x.Size,x.Mtime,x.Path,x.Key,x.Root,x.RootKey}
}

type experimentFrozenWire struct {
	Rule int
	Naming string
	File VirtualFile
	Observation experimentObservation
	MetadataHash [32]byte
	Comments []string
	Cover *CoverImage
	CUE *virtualCUEEvidence
	CUEObservation *experimentObservation
	Composite *frozenCompositeEvidence
	CompositeObservation *experimentObservation
	PartObservations []experimentObservation
}

func experimentEncodeFrozen(e frozenVirtualTrack,naming string) ([]byte,[32]byte,error) {
	w:=experimentFrozenWire{Rule:VirtualOutputVersion,Naming:naming,File:e.file,Observation:experimentFreezeObservation(e.observation),MetadataHash:e.metadataHash,Comments:e.comments,Cover:e.cover,CUE:e.cue,Composite:e.composite}
	if e.cue!=nil {v:=experimentFreezeObservation(e.cue.observed);w.CUEObservation=&v}
	if e.composite!=nil {
		v:=experimentFreezeObservation(e.composite.observed);w.CompositeObservation=&v
		for _,p:=range e.composite.Parts{w.PartObservations=append(w.PartObservations,experimentFreezeObservation(p.observed))}
	}
	raw,err:=json.Marshal(w)
	return raw,sha256.Sum256(raw),err
}

func experimentDecodeFrozen(raw []byte,digest [32]byte,naming string) (out frozenVirtualTrack,err error) {
	if len(raw)==0||len(raw)>1<<20||sha256.Sum256(raw)!=digest{return out,errors.New("投影摘要或长度错误")}
	var w experimentFrozenWire
	d:=json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err=d.Decode(&w);err!=nil{return out,err}
	if err=d.Decode(new(any));err!=io.EOF{return out,errors.New("多余投影内容")}
	if w.Rule!=VirtualOutputVersion||w.Naming!=naming||(w.CUE==nil)!=(w.CUEObservation==nil)||(w.Composite==nil)!=(w.CompositeObservation==nil){return out,errors.New("规则或证据不完整")}
	if w.CUE!=nil{w.CUE.observed=w.CUEObservation.thaw()}
	if w.Composite!=nil {
		if len(w.Composite.Parts)!=len(w.PartObservations){return out,errors.New("物理观察不完整")}
		w.Composite.observed=w.CompositeObservation.thaw()
		for i:=range w.Composite.Parts {w.Composite.Parts[i].observed=w.PartObservations[i].thaw()}
	} else if len(w.PartObservations)!=0 {return out,errors.New("多余物理观察")}
	return frozenVirtualTrack{file:w.File,observation:w.Observation.thaw(),metadataHash:w.MetadataHash,comments:w.Comments,cover:w.Cover,cue:w.CUE,composite:w.Composite},nil
}

func experimentCheckFrozenRoundtrip(t *testing.T,s *Store,v *VirtualSnapshot) {
	t.Helper()
	ctx:=t.Context()
	_,err:=s.db.ExecContext(ctx,"CREATE TABLE IF NOT EXISTS experiment_frozen_payload(path TEXT PRIMARY KEY, payload BLOB NOT NULL, digest BLOB NOT NULL)")
	check(t,err)
	_,err=s.db.ExecContext(ctx,"DELETE FROM experiment_frozen_payload");check(t,err)
	tx,err:=s.db.BeginTx(ctx,nil);check(t,err)
	defer tx.Rollback()
	var total int
	var ordinary,cueCount,composite,hidden int
	for path,e:=range v.entries {
		raw,digest,err:=experimentEncodeFrozen(e,s.virtualConfig.Naming);check(t,err)
		if e.cue!=nil {cueCount++} else if e.composite!=nil {composite++} else {ordinary++}
		if e.file.HTOAConfirmationID!=0{hidden++}
		if bytes.Contains(raw,[]byte("\"body\""))||bytes.Contains(raw,[]byte("\"receipt_json\"")){t.Fatal("不应保存原件正文或收据")}
		_,err=tx.ExecContext(ctx,"INSERT INTO experiment_frozen_payload VALUES(?,?,?)",path,raw,digest[:]);check(t,err)
		total+=len(raw)
	}
	check(t,tx.Commit())
	// 重新打开独立 Store，真实 SQLite 持久读取；旧实例不写入。
	reopened,err:=OpenConfigured(ctx,s.dataDir,s.virtualConfig);check(t,err)
	defer reopened.Close()
	rows,err:=reopened.db.QueryContext(ctx,"SELECT path,payload,digest FROM experiment_frozen_payload ORDER BY path");check(t,err)
	entries:=make(map[string]frozenVirtualTrack)
	for rows.Next(){
		var path string
		var raw,hash []byte
		check(t,rows.Scan(&path,&raw,&hash))
		if len(hash)!=32{t.Fatal("摘要长度")}
		var digest [32]byte;copy(digest[:],hash)
		got,err:=experimentDecodeFrozen(raw,digest,s.virtualConfig.Naming);check(t,err)
		if !reflect.DeepEqual(got,v.entries[path]){t.Fatalf("冻结字段往返不一致: %s\n%#v\n%#v",path,got,v.entries[path])}
		corrupt:=bytes.Clone(raw);corrupt[len(corrupt)/2]^=1
		if _,err=experimentDecodeFrozen(corrupt,digest,s.virtualConfig.Naming);err==nil{t.Fatal("损坏记录被接受")}
		other:="title-only";if s.virtualConfig.Naming==other{other="number-title"}
		if _,err=experimentDecodeFrozen(raw,digest,other);err==nil{t.Fatal("旧命名规则记录被接受")}
		entries[path]=got
	}
	check(t,rows.Err());check(t,rows.Close())
	if len(entries)!=len(v.entries)||len(entries)==0{t.Fatal("持久记录数量")}
	restored:=*v
	restored.entries=entries
	restored.store=reopened
	restored.resources=newVirtualResources(s.virtualConfig)
	for path:=range entries{
		read:=func(snap *VirtualSnapshot) []byte {
			f,err:=snap.Open(ctx,path);check(t,err)
			raw,err:=io.ReadAll(io.NewSectionReader(f,0,f.Size()))
			check(t,f.Close());check(t,err);return raw
		}
		if !bytes.Equal(read(v),read(&restored)){t.Fatal("持久计划虚拟输出变化",path)}
	}
	t.Logf("FROZEN_PROJECTION_ROUNDTRIP_EXPERIMENT_PASS entries=%d ordinary=%d cue=%d composite=%d htoa=%d payload_bytes=%d identity_fields=true exact_bytes=true corrupt_rejected=true naming_rejected=true",len(entries),ordinary,cueCount,composite,hidden,total)
}
