package probe

import (
 "context"
 "database/sql"
 "fmt"
 "net/url"
 "path/filepath"
 "runtime"
 "strings"
 "sync"
 "testing"
 "time"

 _ "modernc.org/sqlite"
)

const count=100000
func must(t *testing.T,err error){t.Helper();if err!=nil{t.Fatal(err)}}
func openDB(t *testing.T,path string,n int)*sql.DB{
 t.Helper()
 path=filepath.ToSlash(path)
 if !strings.HasPrefix(path,"/"){path="/"+path}
 u:=url.URL{Scheme:"file",Path:path}
 q:=u.Query()
 q.Add("_pragma","busy_timeout(5000)")
 q.Add("_pragma","foreign_keys(1)")
 u.RawQuery=q.Encode()
 db,err:=sql.Open("sqlite",u.String());must(t,err)
 db.SetMaxOpenConns(n);db.SetMaxIdleConns(n)
 must(t,db.Ping())
 return db
}
func exec(t *testing.T,db interface{Exec(string,...any)(sql.Result,error)},q string,args ...any){
 t.Helper();_,err:=db.Exec(q,args...);must(t,err)
}
func TestSQLiteNoCGO(t *testing.T){
 path:=filepath.Join(t.TempDir(),"fixture.db")
 w:=openDB(t,path,1);defer w.Close()
 var mode,version string
 must(t,w.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode))
 if mode!="wal"{t.Fatal("WAL not enabled",mode)}
 must(t,w.QueryRow("SELECT sqlite_version()").Scan(&version))
 t.Logf("platform=%s/%s sqlite=%s journal=%s",runtime.GOOS,runtime.GOARCH,version,mode)
 // 仅实验属性表，不冻结产品 Schema。
 exec(t,w,"CREATE TABLE source(id INTEGER PRIMARY KEY, bytes INTEGER NOT NULL, frame_offset INTEGER NOT NULL)")
 exec(t,w,"CREATE TABLE attr(id INTEGER PRIMARY KEY, source_id INTEGER NOT NULL REFERENCES source(id), version INTEGER NOT NULL, size INTEGER NOT NULL)")
 start:=time.Now()
 tx,err:=w.Begin();must(t,err)
 defer tx.Rollback()
 s,err:=tx.Prepare("INSERT INTO source VALUES(?,500000,8192)");must(t,err)
 a,err:=tx.Prepare("INSERT INTO attr VALUES(?,?,1,492808)");must(t,err)
 for i:=1;i<=count;i++{_,err=s.Exec(i);must(t,err);_,err=a.Exec(i,i);must(t,err)}
 must(t,s.Close());must(t,a.Close());must(t,tx.Commit())
 t.Logf("seed_rows=%d seed_ms=%d",count,time.Since(start).Milliseconds())
 r:=openDB(t,path,4);defer r.Close()
 // 保留四个物理连接，检查连接级设置。
 ctx:=context.Background()
 cs:=make([]*sql.Conn,0,4)
 for i:=0;i<4;i++{
  c,e:=r.Conn(ctx);must(t,e);cs=append(cs,c)
  var fk,busy int
  must(t,c.QueryRowContext(ctx,"PRAGMA foreign_keys").Scan(&fk))
  must(t,c.QueryRowContext(ctx,"PRAGMA busy_timeout").Scan(&busy))
  if fk!=1||busy!=5000{t.Fatal("connection pragmas",fk,busy)}
 }
 for _,c:=range cs{must(t,c.Close())}
 if _,err=w.Exec("INSERT INTO attr VALUES(100001,100001,1,1)");err==nil{t.Fatal("foreign key not enforced")}
 type entry struct{version,size int64}
 // 属性快照一次批量读取，避免 FUSE 每次 Getattr 访问数据库。
 load:=func()map[int]entry{
  t.Helper();start:=time.Now()
  rows,e:=r.Query("SELECT id,version,size FROM attr ORDER BY id");must(t,e);defer rows.Close()
  m:=make(map[int]entry,count)
  for rows.Next(){var id int;var x entry;must(t,rows.Scan(&id,&x.version,&x.size));m[id]=x}
  must(t,rows.Err())
  if len(m)!=count{t.Fatal("wrong count",len(m))}
  t.Logf("load_rows=%d load_ms=%d",len(m),time.Since(start).Milliseconds())
  return m
 }
 before:=load()
 // 旧短读事务观察 WAL 快照；写者更新 20 行，不能污染旧快照。
 readTx,err:=r.Begin();must(t,err);defer readTx.Rollback()
 var v,size int64
 must(t,readTx.QueryRow("SELECT version,size FROM attr WHERE id=1").Scan(&v,&size))
 if v!=1||size!=492808{t.Fatal("initial attr")}
 start=time.Now()
 exec(t,w,"UPDATE attr SET version=2,size=size+100 WHERE id<=20")
 t.Logf("update_20_ms=%d",time.Since(start).Milliseconds())
 must(t,readTx.QueryRow("SELECT version,size FROM attr WHERE id=1").Scan(&v,&size))
 if v!=1||size!=492808{t.Fatal("WAL snapshot changed")}
 must(t,readTx.Commit())
 after:=load()
 changed:=0
 for id,x:=range after{if x!=before[id]{changed++;if id>20||x.version!=2||x.size!=492908{t.Fatal("wrong change",id)}}}
 if changed!=20{t.Fatal("wrong changed count",changed)}
 t.Logf("changed=%d reusable=%d",changed,count-changed)
 rollback,err:=w.Begin();must(t,err)
 exec(t,rollback,"UPDATE attr SET size=0 WHERE id=1")
 must(t,rollback.Rollback())
 // 单写者连接，四并发读取连接，有限短事务，不持有长事务。
 var wg sync.WaitGroup
 errs:=make(chan error,5)
 start=time.Now()
 for worker:=0;worker<4;worker++{
  wg.Add(1);go func(k int){defer wg.Done()
   for i:=0;i<2000;i++{
    id:=21+(k*2000+i)%(count-20)
    var x entry
    if e:=r.QueryRow("SELECT version,size FROM attr WHERE id=?",id).Scan(&x.version,&x.size);e!=nil{errs<-e;return}
    if x.version!=1||x.size!=492808{errs<-fmt.Errorf("unchanged row %d corrupted",id);return}
   }
  }(worker)
 }
 wg.Add(1);go func(){defer wg.Done()
  for i:=0;i<100;i++{if _,e:=w.Exec("UPDATE attr SET version=version+1 WHERE id=1");e!=nil{errs<-e;return}}
 }()
 wg.Wait();close(errs)
 for e:=range errs{must(t,e)}
 t.Logf("concurrent_reads=8000 writes=100 wall_ms=%d reader_open=%d writer_open=%d",time.Since(start).Milliseconds(),r.Stats().OpenConnections,w.Stats().OpenConnections)
 must(t,r.Close());must(t,w.Close())
 reopened:=openDB(t,path,1);defer reopened.Close()
 must(t,reopened.QueryRow("SELECT version,size FROM attr WHERE id=1").Scan(&v,&size))
 if v!=102||size!=492908{t.Fatal("reopen or rollback failed",v,size)}
 var result string
 must(t,reopened.QueryRow("PRAGMA quick_check").Scan(&result))
 if result!="ok"{t.Fatal("quick_check",result)}
 t.Log("reopen, rollback, foreign keys and quick_check PASS")
}
