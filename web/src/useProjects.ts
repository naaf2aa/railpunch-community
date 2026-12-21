import { useSyncExternalStore } from 'react'
import { getMe, getProjects, subscribeMe, subscribeProjects } from './model'

/** 프로젝트 목록이 바뀌면(서버에서 받음, 새로 만듦) 다시 그린다. */
export const useProjects = () => useSyncExternalStore(subscribeProjects, getProjects)

export const useMe = () => useSyncExternalStore(subscribeMe, getMe)
