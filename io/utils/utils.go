package utils

import (
	//"bytes"
	"io"
	//"encoding/json"
	//"fmt"
	"log"
	//"net/http"
	"os"
	// "github.com/sisoputnfrba/tp-golang/io/globals"
	// "github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsIO.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}
