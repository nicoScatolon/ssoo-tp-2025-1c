package utils

import (
	//"bytes"
	//"encoding/json"
	//"fmt"
	"io"
	"log"

	//"net/http"
	"os"
	//	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	//
	// "github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsMemoria.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

// func InicializarConexion(){
//     if globals.ClientConfig == nil {
//         log.Fatal("No se puede establecer conexión, configuración no inicializada.")
//     }
// 	connectionUtils.EnviarMensaje(globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, "Soy el Modulo de Kernel")
// }
