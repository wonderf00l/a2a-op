/* groovylint-disable LineLength */
def withBuildCred(closure) {
    withCredentials([usernamePassword(
            credentialsId: 'tuz_sbt_ci_sybuild',
            passwordVariable: 'PASSWORD',
            usernameVariable: 'USER')]) {
                closure()
            }
}

def onDistrib(app, distr) {
    devsecopsConfig = readYaml file: '../../package/conf/pipeline.yml'
    component = devsecopsConfig['fp']['component_code']
    def buildEnvs = env.getEnvironment()
    def profile = buildEnvs['BUILD_PROFILE']
    def nexus_ci = buildEnvs['NEXUS_URL']
    println("profile: $profile")
    def distArtifactId = buildEnvs['DIST_ARTIFACT_ID']
    println("distArtifactId: $distArtifactId")
    def version_meta = devsecopsConfig['fp']['version_meta']

    def version = devsecopsConfig['fp']['version'] + '-' + buildEnvs['BUILD_NUMBER']
    if (version_meta != null) {
        version += '_' + version_meta
    }

    print "branch: $app.branch"
    print "dockerTag: $version"
    def commit = sh(returnStdout: true, script: 'git rev-parse HEAD').trim()
    print "commit: $commit"

    if (component == null || component == '') {
        echo 'Не указан компонент сборки' // На время переходного периода, когда PR с Jenkinsfile уже есть
        manager.buildAborted()  //
    }

    if (component != 'RTAR') {
        echo "Неподдерживаемый компонент сборки $component" // На время переходного периода, когда PR с Jenkinsfile уже есть
        manager.buildAborted()  //
    }

    prInfo = [from: app.branch, to: 'master', id: devsecopsConfig['fp']['version']]

    argBuildImage = buildEnvs['GO_BUILD_IMAGE']

    if (argBuildImage == null || argBuildImage == '') {
        argBuildImage = 'portal.works.prod.sbt:8999/sbt_docker/ci90000087_asgtmq/golang-builder:1.24.2-ubi9'
    }

    argImage = buildEnvs['BASE_IMAGE']

    if (argImage == null || argBuildImage == '') {
        argImage = 'portal.works.prod.sbt:8999/sbt_docker/ci90000459_slo/slo/container-8-ubi-sbt:8.8.3-234'
    }

    withBuildCred {
        println "docker login ${argBuildImage}"
        sh "docker login -u '${USER}' -p '${PASSWORD}' ${argBuildImage}"
    }

    ctrlBuildToolsVersion = buildEnvs['CTRL_BUILD_TOOLS_VERSION']

    withBuildCred {
        println 'Получаем файл controller-build-tools'

        sh(script: "curl -D- -k  --user '${USER}:${PASSWORD}' ${nexus_ci}/ru/sbt/synapse/controller-build-tools/${ctrlBuildToolsVersion}/controller-build-tools-${ctrlBuildToolsVersion}.tar.gz  --output controller-build-tools.tar.gz")
    }

    buildArgs = "--build-arg BASE_IMAGE=${argBuildImage} --build-arg VERSION=${version} --build-arg COMMIT=${commit}" +
                " --build-arg BRANCH=${app.branch} --build-arg CONTROLLER_TOOLS_VERSION=v${ctrlBuildToolsVersion}"

    skipTests = buildEnvs['SKIP_TESTS'] == 'true'

    if (skipTests) {
        buildArgs += ' --build-arg BUILD_CMD=build-controller-no-vet'
    } else {
        runTests(prInfo, buildEnvs, argBuildImage)
    }
    dockerImageName = 'build-img'


    sh "docker build ${buildArgs} --network host --progress=plain -f DockerfileBuild ./  -t $dockerImageName"
    id = sh(script: "docker create $dockerImageName sh", returnStdout: true)
//    def helmCrdPath = './config/helm/application/ahac-base/templates/apps.synapse.sber_applications.yaml'
    sh "docker cp ${id.trim()}:/go/src/app/bin/manager ./manager"
//   sh "docker cp ${id.trim()}:/go/src/app/config/crd/bases/apps.synapse.sber_applications.yaml ${helmCrdPath}"
    sh "docker rm -v ${id.trim()}"

    def crdYaml = readYaml file: helmCrdPath
    crdYaml['metadata']['annotations']['helm.sh/hook'] = 'pre-install'
    crdYaml['metadata']['annotations']['helm.sh/resource-policy'] = 'keep'
    sh "rm -f ${helmCrdPath}"
    writeYaml file: helmCrdPath, data: crdYaml

    def crdTxt = readFile(file: helmCrdPath)
    crdTxt = '{{- if .Values.crd.install -}} \n' + crdTxt + '{{- end}}'
    writeFile(file: helmCrdPath, text: crdTxt)
    deploymentUnit = 'rtar'
    if (distArtifactId == 'rtar-bin') {
        distr.addDockerItems("$deploymentUnit", 'Dockerfile')
        distr.addBH('manager')
    }

}

def onPR(prInfo) {
    buildEnvs = env.getEnvironment()

    println prInfo
    prInfo.id = BITBUCKET_PULL_REQUEST_ID
    argBuildImage = buildEnvs['GO_BUILD_IMAGE']

    if (argBuildImage == null || argBuildImage == '') {
        argBuildImage = 'portal.works.prod.sbt:8999/sbt_docker/ci90000087_asgtmq/golang-builder:1.24.2-ubi9'
    }

    runTests(prInfo, buildEnvs, argBuildImage)
}

def runTests(prInfo, buildEnvs, argBuildImage) {
    dockerImageName = 'test-img'
    def nexus_ci = buildEnvs['NEXUS_URL']

    withBuildCred {
        sh "docker login -u '${USER}' -p '${PASSWORD}' ${argBuildImage}"
    }

    stage('Выполнение тестов') {
        argUseGOProxy = buildEnvs['OSC_GOPROXY']
        useGOProxy = false
        if (argUseGOProxy != null || argUseGOProxy != '') {
            useGOProxy = argUseGOProxy == 'true'
        }

        envtestK8sVersion = buildEnvs['ENVTEST_K8S_VERSION']
        buildArg = "--build-arg BASE_IMAGE=${argBuildImage} --build-arg CONTROLLER_TOOLS_VERSION=v${ctrlBuildToolsVersion} --build-arg ENVTEST_K8S_VERSION=${envtestK8sVersion}"

        if (useGOProxy == true) {
            withCredentials([string(credentialsId: 'kav_sberosc_token', variable: 'OSC_TOKEN')]) {
                buildArg += " --build-arg \"DEPS_PROXY=https://token:${OSC_TOKEN}@osc.prod.sbt/proxy/fetch/golang GOSUMDB=off GO111MODULE=on\""
                buildArg += ' --build-arg BUILD_MODE=mod'
            }
        }

        sh "docker build ${buildArg} --network host --progress=plain -f DockerfileTest ./  -t $dockerImageName"
        id = sh(script: "docker create $dockerImageName sh", returnStdout: true)
        sh 'mkdir -p bin'
        sh "docker cp ${id.trim()}:/go/src/app/bin/cover.out ./bin/cover.out"
        sh "docker cp ${id.trim()}:/go/src/app/bin/report.xml ./bin/report.xml"
        sh "docker rm -v ${id.trim()}"
    }

    stage('Проверка Sonar') {
            withCredentials([string(credentialsId: 'tuz_sbt_ci_sybuild_sonarqube', variable: 'SONAR_TOKEN')]) {
            println 'Запускаем Sonar'
            sonarTool = tool name: 'sonar-scanner', type: 'hudson.plugins.sonar.SonarRunnerInstallation'

            println(sonarTool)
            sonarBin =  "$sonarTool/sonar-scanner"
            if (fileExists('./sonar-project.properties')) {
                dir('.') {
                    sonarFlags = "-Dsonar.pullrequest.key=${prInfo.id} " +
                            "-Dsonar.pullrequest.branch=${prInfo.from} " +
                            "-Dsonar.login=${SONAR_TOKEN} " +
                            "-Dsonar.pullrequest.base=${prInfo.to} "
                    try {
                        sh "${sonarBin} ${sonarFlags}"
                } catch (e) {
                        error "Произошла ошибка при вызове Sonar сканирования:\n$e"
                    }
                }
            } else {
                error 'Отсутствует файл sonar-project.properties'
            }
            }
    }
}

return wrapJenkinsfile(this)