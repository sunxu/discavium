package main

import (
 "bytes"
 "encoding/binary"
 "image"
 "image/color"
 "image/png"
 "io"
 "testing"
)

// 构造 RGB8 PNG 及模拟 FLAC 元数据；真实音频由外部 flac 解码器验收。
func testPicture(t *testing.T) []byte{
 t.Helper()
 // png.Encode 对完全不透明 RGBA 自动使用 RGB8。
 im:=image.NewRGBA(image.Rect(0,0,2,2))
 for y:=0;y<2;y++{for x:=0;x<2;x++{im.SetRGBA(x,y,color.RGBA{R:50,G:100,B:200,A:255})}}
 var b bytes.Buffer
 if err:=png.Encode(&b,im);err!=nil{t.Fatal(err)}
 return b.Bytes()
}

func testSource(t *testing.T)[]byte{
 t.Helper()
 var b bytes.Buffer
 b.WriteString("fLaC")
 stream:=make([]byte,34)
 binary.BigEndian.PutUint16(stream,4096)
 if err:=appendBlock(&b,metadataBlock{0,stream},false);err!=nil{t.Fatal(err)}
 if err:=appendBlock(&b,metadataBlock{1,make([]byte,20)},true);err!=nil{t.Fatal(err)}
 b.WriteString("synthetic-frames-not-a-valid-flac")
 return b.Bytes()
}

func TestViewReadAt(t *testing.T){
 raw:=testSource(t)
 v,err:=newFLACView(bytes.NewReader(raw),int64(len(raw)),"测试标题",testPicture(t))
 if err!=nil{t.Fatal(err)}
 expected:=append(append([]byte{},v.header...),raw[v.frameOffset:]...)
 for off:=int64(0);off<=v.size+1;off++{
  for _,size:=range []int{1,7,31,4096}{
   b:=make([]byte,size)
   n,err:=v.ReadAt(b,off)
   start:=min(off,v.size)
   end:=min(start+int64(size),v.size)
   if !bytes.Equal(b[:n],expected[start:end]){t.Fatalf("偏移 %d 长度 %d 错误",off,size)}
   if end-start<int64(size){if err!=io.EOF{t.Fatalf("预期 EOF: %v",err)}}else if err!=nil{t.Fatal(err)}
  }
 }
 if _,err:=v.ReadAt(make([]byte,1),-1);err==nil{t.Fatal("负偏移未拒绝")}
}

func TestRejectBadMetadata(t *testing.T){
 raw:=testSource(t)
 for _,b:=range [][]byte{raw[:20],append([]byte("BAD!"),raw[4:]...),append(append([]byte{},raw[:4]...),[]byte{0x84,0,0,0}...)}{
  if _,err:=newFLACView(bytes.NewReader(b),int64(len(b)),"x",testPicture(t));err==nil{t.Fatal("错误元数据被接受")}
 }
}

func TestTruncatedSource(t *testing.T){
 raw:=testSource(t)
 v,err:=newFLACView(bytes.NewReader(raw),int64(len(raw)),"x",testPicture(t));if err!=nil{t.Fatal(err)}
 v.src=bytes.NewReader(raw[:len(raw)-1])
 buf:=make([]byte,10)
 if _,err:=v.ReadAt(buf,v.size-10);err!=io.ErrUnexpectedEOF{t.Fatalf("源截断未正确报告: %v",err)}
}
