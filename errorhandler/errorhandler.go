package errorhandler

import "log"

// Catch は err が非 nil の時にプロセスを log.Fatal で落とす。
// 旧版は ...interface{} を取り型アサーションで error を取り出していたが、
// 呼び出しごとの variadic スライス確保と interface boxing を回避するため
// シグネチャを単一 error に絞った (呼び出し点は全て error を直接渡している)。
func Catch(err error) {
	if err != nil {
		log.Fatalf("error: %v", err)
	}
}
