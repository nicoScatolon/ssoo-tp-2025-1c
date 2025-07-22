package main

import (

	// "net/http"
	// "strconv"
	"log"
	//"fmt"
	//"os"
	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	"github.com/sisoputnfrba/tp-golang/kernel/utils"
	connectionUtils "github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func main() {

	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("configKernel/config.json", globals.ClientConfig)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}

	utils.ConfigurarLogger()
	utils.InitColas()
	utils.IniciarServidor()

	go utils.InicializarLargoPlazo()
	go utils.InicializarCortoPlazo()

	utils.INIT_PROC("Pepe", 100)

	//utils.ProcesoInicial()
	select {}
}
